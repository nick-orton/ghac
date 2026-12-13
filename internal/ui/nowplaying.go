package ui

import (
	"fmt"
	"strings"
	"time"
)

// PlayerState holds the data needed to render the now-playing bar.
// The root model populates this from its MPD message fields.
type PlayerState struct {
	Status        string // "play", "pause", "stop"
	Title         string
	Artist        string
	Album         string
	StationName   string // radio station name (from radio list or ICY Name)
	File          string // fallback when metadata absent
	Elapsed       time.Duration
	TotalDuration time.Duration
	Random        bool // true when MPD random (shuffle) mode is active
}

// isLiveStream reports whether the current item is a live radio/HTTP stream
// with no fixed total duration.
func (p PlayerState) isLiveStream() bool {
	if p.TotalDuration > 0 {
		return false
	}
	return p.StationName != "" ||
		strings.HasPrefix(p.File, "http://") ||
		strings.HasPrefix(p.File, "https://")
}

// displayName returns the best available label for the current song or stream.
// For radio streams it prefers "StationName – Title" (or "StationName" alone).
// For library tracks it prefers "Title – Artist – Album", degrades gracefully
// when fields are absent, and falls back to filename when no metadata is available.
func (p PlayerState) displayName() string {
	if p.StationName != "" {
		if p.Title != "" && p.Title != p.StationName {
			return p.StationName + symSeparator + p.Title
		}
		return p.StationName
	}
	if p.Title != "" && p.Artist != "" && p.Album != "" {
		return p.Title + symSeparator + p.Artist + symSeparator + p.Album
	}
	if p.Title != "" && p.Artist != "" {
		return p.Title + symSeparator + p.Artist
	}
	if p.Title != "" {
		return p.Title
	}
	if p.File != "" {
		return p.File
	}
	return ""
}

// NowPlayingView renders the now-playing bar at the given terminal width.
// When nothing is playing it shows a placeholder. When a song is active it
// shows: [state] title – artist  ━━━━━━░░░░  0:23 / 3:45
func NowPlayingView(state PlayerState, width int) string {
	if width <= 0 {
		width = 80
	}

	randomIndicator := ""
	if state.Random {
		randomIndicator = "[Z] "
	}

	if state.Status == "" || state.Status == "stop" || state.displayName() == "" {
		placeholder := randomIndicator + "[ No song playing ]"
		line := fmt.Sprintf("%-*s", width, placeholder)
		return styleNowPlaying.Render(line)
	}

	stateIcon := symPlay
	if state.Status == "pause" {
		stateIcon = symPause
	}

	name := state.displayName()
	if state.isLiveStream() {
		timeRaw := "LIVE  " + formatTime(state.Elapsed)
		// overhead: randomIndicator + icon(1) + space(1) + space(1) + time
		overhead := len(randomIndicator) + 1 + 1 + 1 + len(timeRaw)
		if overhead >= width {
			line := fmt.Sprintf("%-*s", width, randomIndicator+stateIcon+" "+name)
			return styleNowPlaying.Render(truncate(line, width))
		}
		nameWidth := width - overhead
		name = truncate(name, nameWidth)
		name = fmt.Sprintf("%-*s", nameWidth, name)
		line := randomIndicator + stateIcon + " " + name + " " + styleTime.Render(timeRaw)
		return styleNowPlaying.Render(line)
	}

	// timeRaw is used for layout width calculation (no ANSI codes).
	// The styled version is used in the final rendered line.
	timeRaw := formatTime(state.Elapsed) + " / " + formatTime(state.TotalDuration)
	progressBarWidth := 20
	// overhead: randomIndicator + icon(1) + space(1) + bar(progressBarWidth) + space(1) + time
	overhead := len(randomIndicator) + 1 + 1 + progressBarWidth + 1 + len(timeRaw)
	if overhead >= width {
		// Terminal too narrow: show just name truncated (with indicator if present).
		line := fmt.Sprintf("%-*s", width, randomIndicator+stateIcon+" "+name)
		return styleNowPlaying.Render(truncate(line, width))
	}

	nameWidth := width - overhead
	name = truncate(name, nameWidth)
	name = fmt.Sprintf("%-*s", nameWidth, name)

	bar := progressBar(state.Elapsed, state.TotalDuration, progressBarWidth)
	styledTime := styleTime.Render(timeRaw)

	line := randomIndicator + stateIcon + " " + name + bar + " " + styledTime
	return styleNowPlaying.Render(line)
}

// progressBar renders a fixed-width progress bar using block characters.
// filled portion uses "█", unfilled uses "░".
func progressBar(elapsed, total time.Duration, width int) string {
	if width <= 0 {
		return ""
	}
	if total <= 0 {
		return strings.Repeat(symEmpty, width)
	}
	ratio := float64(elapsed) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * float64(width))
	empty := width - filled
	return styleProgressFill.Render(strings.Repeat(symFilled, filled)) +
		styleProgressEmpty.Render(strings.Repeat(symEmpty, empty))
}

// formatTime formats a duration as m:ss (e.g. "3:07"). Handles durations
// longer than an hour by showing h:mm:ss.
func formatTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int(d.Seconds())
	sec := totalSec % 60
	min := (totalSec / 60) % 60
	hrs := totalSec / 3600
	if hrs > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hrs, min, sec)
	}
	return fmt.Sprintf("%d:%02d", min, sec)
}

// truncate cuts s to at most maxRunes runes, appending "…" if truncated.
func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-1]) + symEllipsis
}
