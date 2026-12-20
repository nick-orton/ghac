package mpd

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	gompd "github.com/fhs/gompd/v2/mpd"
)

// Client wraps two gompd connections: one for commands and one for idle
// watching. Command calls are serialized by mu and automatically reconnect if
// MPD closes an idle command connection (MPD's default timeout is 60s).
type Client struct {
	mu   sync.Mutex
	cmd  *gompd.Client
	idle *gompd.Watcher
	addr string
}

// Connect dials MPD at addr (e.g. "192.168.1.10:6600"), establishing both
// the command connection and the idle watcher. Returns a ready-to-use
// Client. The caller must call Close() when done.
func Connect(addr string) (*Client, error) {
	cmd, err := gompd.Dial("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("mpd command connection: %w", err)
	}

	idle, err := gompd.NewWatcher("tcp", addr, "", "player", "playlist", "options", "stored_playlist")
	if err != nil {
		_ = cmd.Close()
		return nil, fmt.Errorf("mpd idle connection: %w", err)
	}

	return &Client{cmd: cmd, idle: idle, addr: addr}, nil
}

// Close closes both MPD connections.
func (c *Client) Close() {
	_ = c.idle.Close()
	c.mu.Lock()
	_ = c.cmd.Close()
	c.mu.Unlock()
}

// do runs fn against the command connection. If fn fails with a transport
// error (such as broken pipe or EOF after MPD's idle timeout) rather than an
// MPD protocol error, do transparently redials the command connection and
// retries fn once.
func (c *Client) do(fn func(*gompd.Client) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	err := fn(c.cmd)
	if err == nil {
		return nil
	}
	var mpdErr gompd.Error
	if errors.As(err, &mpdErr) {
		return err
	}

	// Transport error — redial and retry once.
	newCmd, dialErr := gompd.Dial("tcp", c.addr)
	if dialErr != nil {
		return err
	}
	_ = c.cmd.Close()
	c.cmd = newCmd
	return fn(c.cmd)
}

// Ping sends a no-op command to keep the command connection alive.
func (c *Client) Ping() error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Ping()
	})
}

// Status returns the current player state as a MsgPlayerState.
func (c *Client) Status() (MsgPlayerState, error) {
	return c.queryPlayerState()
}

// CurrentSong returns metadata for the currently playing song.
func (c *Client) CurrentSong() (Song, error) {
	var attrs gompd.Attrs
	err := c.do(func(cmd *gompd.Client) error {
		var e error
		attrs, e = cmd.CurrentSong()
		return e
	})
	if err != nil {
		return Song{}, fmt.Errorf("mpd CurrentSong: %w", err)
	}
	return songFromAttrs(attrs), nil
}

// Play resumes or starts playback. If MPD is paused it unpauses; if stopped
// it begins from the current position (or the first song).
func (c *Client) Play() error {
	// MPD's `play` without a position resumes where it left off.
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Play(-1)
	})
}

// Pause pauses playback. Has no effect when already paused.
func (c *Client) Pause() error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Pause(true)
	})
}

// PlaylistInfo returns all songs currently in the MPD playback queue.
func (c *Client) PlaylistInfo() ([]PlaylistEntry, error) {
	var attrs []gompd.Attrs
	err := c.do(func(cmd *gompd.Client) error {
		var e error
		attrs, e = cmd.PlaylistInfo(-1, -1)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("mpd PlaylistInfo: %w", err)
	}
	entries := make([]PlaylistEntry, len(attrs))
	for i, a := range attrs {
		pos, _ := strconv.Atoi(a["Pos"])
		entries[i] = PlaylistEntry{
			Song: songFromAttrs(a),
			Pos:  pos,
		}
	}
	return entries, nil
}

// PlayAt starts playing the song at the given 0-indexed playlist position.
func (c *Client) PlayAt(pos int) error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Play(pos)
	})
}

// Delete removes the song at the given 0-indexed playlist position.
func (c *Client) Delete(pos int) error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Delete(pos, -1)
	})
}

// Clear removes all songs from the playlist and stops playback.
func (c *Client) Clear() error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Clear()
	})
}

// Move moves the song at position from to position to in the playlist.
func (c *Client) Move(from, to int) error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Move(from, -1, to)
	})
}

// ListInfo lists the contents of the directory at path. Use an empty string
// for the root of the music library. Playlist entries in the response are
// skipped. Entries are returned with directories before files, sorted
// alphabetically by name (case-insensitive). Note: gompd's ListInfo lowercases
// all attribute keys.
func (c *Client) ListInfo(path string) ([]DirEntry, error) {
	var attrs []gompd.Attrs
	err := c.do(func(cmd *gompd.Client) error {
		var e error
		attrs, e = cmd.ListInfo(path)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("mpd ListInfo: %w", err)
	}
	entries := make([]DirEntry, 0, len(attrs))
	for _, a := range attrs {
		if uri, ok := a["directory"]; ok {
			entries = append(entries, DirEntry{
				Name:  mpdBase(uri),
				Path:  uri,
				IsDir: true,
			})
		} else if uri, ok := a["file"]; ok {
			entries = append(entries, DirEntry{
				Name:  mpdBase(uri),
				Path:  uri,
				IsDir: false,
				// gompd's ListInfo lowercases all attribute keys (unlike
				// PlaylistInfo/CurrentSong which preserve MPD's capitalization).
				// Do NOT replace this with songFromAttrs — it uses "Title" etc.
				Song: Song{
					Title:  a["title"],
					Artist: a["artist"],
					Album:  a["album"],
					File:   uri,
				},
			})
		}
		// playlist entries are skipped
	}
	sortDirEntries(entries)
	return entries, nil
}

// sortDirEntries orders directory entries with directories before files, and
// alphabetically by Name (case-insensitive, with case-sensitive tie-breaking)
// within each group.
func sortDirEntries(entries []DirEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
}

// Add appends the song or directory at uri to the MPD playback queue.
// MPD enqueues directories recursively.
func (c *Client) Add(uri string) error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Add(uri)
	})
}

// Random sets MPD's random (shuffle) mode on or off.
func (c *Client) Random(on bool) error {
	return c.do(func(cmd *gompd.Client) error {
		return cmd.Random(on)
	})
}

// UpdateLibrary sends the MPD update command for the given URI (directory
// path relative to the music root). An empty string triggers a full library
// rescan. The MPD job ID is discarded; the caller does not need to track it.
func (c *Client) UpdateLibrary(uri string) error {
	return c.do(func(cmd *gompd.Client) error {
		_, err := cmd.Update(uri)
		return err
	})
}

// ListRadioStations returns all MPD stored playlists prefixed with
// RadioPlaylistPrefix, sorted alphabetically by display name.
func (c *Client) ListRadioStations() ([]RadioStation, error) {
	var playlists []gompd.Attrs
	err := c.do(func(cmd *gompd.Client) error {
		var e error
		playlists, e = cmd.ListPlaylists()
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("mpd ListPlaylists: %w", err)
	}
	stations := make([]RadioStation, 0)
	for _, p := range playlists {
		plName := p["playlist"]
		if !strings.HasPrefix(plName, RadioPlaylistPrefix) {
			continue
		}
		displayName := strings.TrimPrefix(plName, RadioPlaylistPrefix)
		if displayName == "" {
			continue
		}
		var url string
		var contents []gompd.Attrs
		if err := c.do(func(cmd *gompd.Client) error {
			var e error
			contents, e = cmd.PlaylistContents(plName)
			return e
		}); err == nil && len(contents) > 0 {
			url = contents[0]["file"]
		}
		stations = append(stations, RadioStation{
			Name:         displayName,
			PlaylistName: plName,
			URL:          url,
		})
	}
	sort.Slice(stations, func(i, j int) bool {
		return strings.ToLower(stations[i].Name) < strings.ToLower(stations[j].Name)
	})
	return stations, nil
}

// PlayRadioStation clears the current playback queue, loads the stored
// playlist for the station, and starts playback at position 0.
func (c *Client) PlayRadioStation(playlistName string) error {
	if err := c.do(func(cmd *gompd.Client) error {
		return cmd.Clear()
	}); err != nil {
		return fmt.Errorf("mpd Clear: %w", err)
	}
	if err := c.do(func(cmd *gompd.Client) error {
		return cmd.PlaylistLoad(playlistName, -1, -1)
	}); err != nil {
		return fmt.Errorf("mpd PlaylistLoad: %w", err)
	}
	if err := c.do(func(cmd *gompd.Client) error {
		return cmd.Play(0)
	}); err != nil {
		return fmt.Errorf("mpd Play: %w", err)
	}
	return nil
}

// AddRadioStation creates a new stored playlist named "radio: <name>" with the
// given stream URL.
func (c *Client) AddRadioStation(name, url string) error {
	plName := RadioPlaylistPrefix + name
	if err := c.do(func(cmd *gompd.Client) error {
		return cmd.PlaylistAdd(plName, url)
	}); err != nil {
		return fmt.Errorf("mpd PlaylistAdd: %w", err)
	}
	return nil
}

// UpdateRadioStation updates an existing radio station's name and/or stream URL.
func (c *Client) UpdateRadioStation(oldPlaylistName, newName, oldURL, newURL string) error {
	newPlaylistName := RadioPlaylistPrefix + newName
	if newPlaylistName != oldPlaylistName {
		if err := c.do(func(cmd *gompd.Client) error {
			return cmd.PlaylistRename(oldPlaylistName, newPlaylistName)
		}); err != nil {
			return fmt.Errorf("mpd PlaylistRename: %w", err)
		}
	}
	if newURL != oldURL {
		if err := c.do(func(cmd *gompd.Client) error {
			return cmd.PlaylistClear(newPlaylistName)
		}); err != nil {
			return fmt.Errorf("mpd PlaylistClear: %w", err)
		}
		if err := c.do(func(cmd *gompd.Client) error {
			return cmd.PlaylistAdd(newPlaylistName, newURL)
		}); err != nil {
			return fmt.Errorf("mpd PlaylistAdd: %w", err)
		}
	}
	return nil
}

// RemoveRadioStation deletes the stored playlist for the given radio station.
func (c *Client) RemoveRadioStation(playlistName string) error {
	if err := c.do(func(cmd *gompd.Client) error {
		return cmd.PlaylistRemove(playlistName)
	}); err != nil {
		return fmt.Errorf("mpd PlaylistRemove: %w", err)
	}
	return nil
}

// mpdBase returns the final path segment of an MPD URI, which always uses
// forward slashes regardless of the operating system.
func mpdBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// ListenIdle returns a tea.Cmd that blocks until the next MPD player or
// playlist event, queries the relevant state, and returns the appropriate
// message (MsgPlayerState or MsgPlaylistChanged). Call the returned Cmd
// again from Update to keep listening.
func (c *Client) ListenIdle() tea.Cmd {
	return func() tea.Msg {
		select {
		case subsystem, ok := <-c.idle.Event:
			if !ok || subsystem == "" {
				return MsgError{Err: fmt.Errorf("mpd idle channel closed")}
			}
			switch subsystem {
			case "playlist":
				entries, err := c.PlaylistInfo()
				if err != nil {
					return MsgError{Err: err}
				}
				return MsgPlaylistChanged{Entries: entries}
			case "stored_playlist":
				stations, err := c.ListRadioStations()
				if err != nil {
					return MsgError{Err: err}
				}
				return MsgRadioStationsChanged{Stations: stations}
			default: // "player" and other subsystems map to player state
				state, err := c.queryPlayerState()
				if err != nil {
					return MsgError{Err: err}
				}
				return state
			}
		case err := <-c.idle.Error:
			if err != nil {
				return MsgError{Err: fmt.Errorf("mpd idle error: %w", err)}
			}
			return MsgError{Err: fmt.Errorf("mpd idle: unknown error")}
		}
	}
}

// queryPlayerState fetches status + current song from the command connection
// and assembles a MsgPlayerState.
func (c *Client) queryPlayerState() (MsgPlayerState, error) {
	var status gompd.Attrs
	err := c.do(func(cmd *gompd.Client) error {
		var e error
		status, e = cmd.Status()
		return e
	})
	if err != nil {
		return MsgPlayerState{}, fmt.Errorf("mpd Status: %w", err)
	}

	song, err := c.CurrentSong()
	if err != nil {
		return MsgPlayerState{}, err
	}

	// status["song"] is absent when the playlist is empty or MPD is stopped
	// with no current position; use -1 as the sentinel for "none playing".
	songPos := -1
	if s := status["song"]; s != "" {
		if p, err := strconv.Atoi(s); err == nil {
			songPos = p
		}
	}

	return MsgPlayerState{
		Status:        status["state"],
		Song:          song,
		Elapsed:       parseDuration(status["elapsed"]),
		TotalDuration: parseDuration(status["duration"]),
		SongPos:       songPos,
		Random:        status["random"] == "1",
		Error:         status["error"],
	}, nil
}

// songFromAttrs converts gompd Attrs to a Song, using File as the fallback
// when title metadata is absent.
func songFromAttrs(attrs gompd.Attrs) Song {
	return Song{
		Title:  attrs["Title"],
		Artist: attrs["Artist"],
		Album:  attrs["Album"],
		Name:   attrs["Name"],
		File:   attrs["file"],
	}
}

// parseDuration parses an MPD time value (float seconds, e.g. "123.456")
// into a time.Duration. Returns 0 on empty input or parse error.
func parseDuration(s string) time.Duration {
	if s == "" {
		return 0
	}
	secs, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return time.Duration(secs * float64(time.Second))
}
