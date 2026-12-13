package mpd

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// RadioPlaylistPrefix is the MPD stored playlist name prefix used to identify
// radio stations. Each station is stored on the MPD server as a single-entry
// stored playlist named "radio: <Name>" containing the stream URL.
const RadioPlaylistPrefix = "radio: "

// Song holds metadata for a single track or stream.
type Song struct {
	Title  string
	Artist string
	Album  string
	Name   string // Icecast/Shoutcast station name (icy-name) for radio streams
	File   string // fallback display when metadata is absent
}

// RadioStation represents a radio station backed by an MPD stored playlist.
type RadioStation struct {
	Name         string // display name (without RadioPlaylistPrefix)
	PlaylistName string // full MPD stored playlist name
	URL          string // stream URL (first entry in the stored playlist)
}

// MsgRadioStationsChanged is emitted when MPD's stored_playlist subsystem
// reports a change (station added, renamed, edited, or deleted on any client).
type MsgRadioStationsChanged struct {
	Stations []RadioStation
}

// PlaylistEntry is one song in the MPD playback queue.
type PlaylistEntry struct {
	Song
	Pos int // 0-indexed position in the playlist
}

// MsgPlayerState is emitted by the idle listener when the MPD player
// state changes. It carries the complete current player state.
type MsgPlayerState struct {
	Status        string // "play", "pause", "stop"
	Song          Song
	Elapsed       time.Duration
	TotalDuration time.Duration
	SongPos       int    // 0-indexed position of current song; -1 if none playing
	Random        bool   // true when MPD random (shuffle) mode is on
	Error         string // MPD status["error"], non-empty when playback failed
}

// MsgPlaylistChanged is emitted when the MPD playlist is modified.
// It carries the full updated playlist contents.
type MsgPlaylistChanged struct {
	Entries []PlaylistEntry
}

// MsgTick is sent every second to advance the progress bar.
type MsgTick struct {
	Time time.Time
}

// DirEntry represents one item in an MPD directory listing.
type DirEntry struct {
	Name  string // basename for display
	Path  string // full MPD URI (relative to music root)
	IsDir bool
	Song  Song // populated for files; zero value for directories
}

// MsgError is sent when the MPD connection is lost or an error occurs.
type MsgError struct {
	Err error
}

// TickCmd returns a tea.Cmd that fires a MsgTick after one second.
// Call it again from Update to keep the ticker running.
func TickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return MsgTick{Time: t}
	})
}
