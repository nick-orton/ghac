package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"ghac/internal/mpd"
)

func sampleStations() []mpd.RadioStation {
	return []mpd.RadioStation{
		{Name: "NTS 1", PlaylistName: "radio: NTS 1", URL: "https://stream-relay-geo.ntslive.net/stream"},
		{Name: "NTS 2", PlaylistName: "radio: NTS 2", URL: "https://stream-relay-geo.ntslive.net/stream2"},
		{Name: "WFMU", PlaylistName: "radio: WFMU", URL: "https://stream0.wfmu.org/freeform-128k"},
	}
}

func keyRune(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func typeText(s radioScreen, text string) radioScreen {
	for _, r := range text {
		if r == ' ' {
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeySpace})
		} else {
			s, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	return s
}

func TestRadioEmptyView(t *testing.T) {
	s := newRadioScreen(nil, nil, "")
	view := s.View()
	if !strings.Contains(view, "No radio stations") {
		t.Errorf("expected empty placeholder, got: %q", view)
	}
}

func TestRadioNavigation(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")

	s, _ = s.Update(keyRune("j"))
	if s.cursor != 1 {
		t.Fatalf("after j: cursor = %d, want 1", s.cursor)
	}

	s, _ = s.Update(keyRune("G"))
	if s.cursor != 2 {
		t.Fatalf("after G: cursor = %d, want 2", s.cursor)
	}

	s, _ = s.Update(keyRune("g"))
	s, _ = s.Update(keyRune("g"))
	if s.cursor != 0 {
		t.Fatalf("after gg: cursor = %d, want 0", s.cursor)
	}

	// Fast jump with f<letter>
	s, _ = s.Update(keyRune("f"))
	if !s.hasPendingF() {
		t.Fatal("expected hasPendingF() = true after f")
	}
	s, _ = s.Update(keyRune("w"))
	if s.cursor != 2 {
		t.Fatalf("after fw: cursor = %d, want 2 (WFMU)", s.cursor)
	}
}

func TestRadioEnterSetsCurrentURL(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")
	s, _ = s.Update(keyRune("j")) // NTS 2
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter})

	want := "https://stream-relay-geo.ntslive.net/stream2"
	if s.currentURL != want {
		t.Errorf("currentURL = %q, want %q", s.currentURL, want)
	}
}

func TestRadioAddStationModal(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")

	// Open Add modal.
	s, _ = s.Update(keyRune("a"))
	if s.modalMode != radioModalAdd {
		t.Fatalf("modalMode = %v, want radioModalAdd", s.modalMode)
	}
	if !s.capturesAllInput() {
		t.Error("capturesAllInput should be true while Add modal is open")
	}
	if title, _, _, _, ok := s.activeModal(); !ok || title != "Add Station" {
		t.Errorf("activeModal() = (%q, ..., %v), want Add Station, true", title, ok)
	}

	// Type name, Tab to URL, type URL, Ctrl-S to save.
	s = typeText(s, "KEXP")
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyTab})
	s = typeText(s, "https://kexp-mp3-128.streamguys1.com/kexp128.mp3")
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	if s.modalMode != radioModalNone {
		t.Fatalf("modal should close after save, modalErr=%q", s.modalErr)
	}
	if len(s.stations) != 4 {
		t.Fatalf("len(stations) = %d, want 4", len(s.stations))
	}
	// Alphabetical sort puts KEXP first.
	if s.stations[0].Name != "KEXP" || s.stations[0].PlaylistName != "radio: KEXP" {
		t.Errorf("stations[0] = %+v, want KEXP", s.stations[0])
	}
	if s.cursor != 0 {
		t.Errorf("cursor = %d, want 0 (newly added KEXP)", s.cursor)
	}
}

func TestRadioAddValidation(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")
	s, _ = s.Update(keyRune("a"))

	// Empty name.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if s.modalErr == "" || s.modalMode != radioModalAdd {
		t.Errorf("expected validation error for empty name, got err=%q mode=%v", s.modalErr, s.modalMode)
	}

	// Slash in name (forbidden by MPD).
	s = typeText(s, "bad/name")
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if !strings.Contains(s.modalErr, "/") {
		t.Errorf("expected slash validation error, got %q", s.modalErr)
	}

	// Duplicate name.
	s.nameInput = []rune("WFMU")
	s.nameCursor = len(s.nameInput)
	s.urlInput = []rune("https://example.com/stream")
	s.urlCursor = len(s.urlInput)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if !strings.Contains(s.modalErr, "exists") {
		t.Errorf("expected duplicate error, got %q", s.modalErr)
	}

	// Esc cancels.
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if s.modalMode != radioModalNone {
		t.Error("expected modal to close on Esc")
	}
}

func TestRadioEditStationModal(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")
	s, _ = s.Update(keyRune("e"))
	if s.modalMode != radioModalEdit {
		t.Fatalf("modalMode = %v, want radioModalEdit", s.modalMode)
	}
	if string(s.nameInput) != "NTS 1" {
		t.Errorf("nameInput = %q, want NTS 1", string(s.nameInput))
	}

	// Change name to "NTS Live 1" and update URL.
	s.nameInput = []rune("NTS Live 1")
	s.nameCursor = len(s.nameInput)
	s.urlInput = []rune("https://stream-relay-geo.ntslive.net/stream-hd")
	s.urlCursor = len(s.urlInput)
	s, _ = s.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	if s.modalMode != radioModalNone {
		t.Fatalf("expected modal to close, err=%q", s.modalErr)
	}
	found := false
	for _, st := range s.stations {
		if st.Name == "NTS Live 1" && st.URL == "https://stream-relay-geo.ntslive.net/stream-hd" {
			found = true
		}
	}
	if !found {
		t.Errorf("edited station not found in %+v", s.stations)
	}
}

func TestRadioDeleteConfirmation(t *testing.T) {
	s := newRadioScreen(nil, sampleStations(), "")

	// Press x to prompt.
	s, _ = s.Update(keyRune("x"))
	if !s.confirmDelete || !s.capturesAllInput() {
		t.Fatal("expected delete confirmation to be active")
	}

	// Press n to cancel.
	s, _ = s.Update(keyRune("n"))
	if s.confirmDelete || len(s.stations) != 3 {
		t.Fatalf("cancel failed: confirmDelete=%v len=%d", s.confirmDelete, len(s.stations))
	}

	// Press x then y to delete.
	s, _ = s.Update(keyRune("x"))
	s, _ = s.Update(keyRune("y"))
	if s.confirmDelete {
		t.Error("confirmDelete should be cleared after y")
	}
	if len(s.stations) != 2 {
		t.Fatalf("len(stations) = %d, want 2", len(s.stations))
	}
	if s.stations[0].Name != "NTS 2" {
		t.Errorf("stations[0].Name = %q, want NTS 2", s.stations[0].Name)
	}
}

func TestRadioTypingQInModalDoesNotQuitApp(t *testing.T) {
	m := New(NewParams{RadioStations: sampleStations()})
	// Switch to Radio tab (4).
	updated, _ := m.Update(keyRune("4"))
	m = updated.(Model)
	if m.activeScreen != screenRadio {
		t.Fatalf("activeScreen = %v, want screenRadio", m.activeScreen)
	}

	// Open Add modal.
	updated, _ = m.Update(keyRune("a"))
	m = updated.(Model)

	// Typing 'q' (e.g., for "WQXR") must NOT return tea.Quit.
	updated, cmd := m.Update(keyRune("q"))
	m = updated.(Model)
	if cmd != nil {
		if _, isQuit := cmd().(tea.QuitMsg); isQuit {
			t.Fatal("typing 'q' inside Add Station modal unexpectedly quit the app")
		}
	}
	rs := m.screens[screenRadio].(radioScreen)
	if string(rs.nameInput) != "q" {
		t.Errorf("nameInput = %q, want %q", string(rs.nameInput), "q")
	}
}

func TestRadioSyncFromMPDMessage(t *testing.T) {
	m := New(NewParams{})
	stations := sampleStations()
	updated, _ := m.Update(mpd.MsgRadioStationsChanged{Stations: stations})
	m = updated.(Model)

	// Simulate MPD playing NTS 1 (no ICY metadata).
	updated, _ = m.Update(mpd.MsgPlayerState{
		Status: "play",
		Song:   mpd.Song{File: "https://stream-relay-geo.ntslive.net/stream"},
	})
	m = updated.(Model)

	got := m.stationNameFor(m.currentSong)
	if got != "NTS 1" {
		t.Errorf("stationNameFor() = %q, want %q", got, "NTS 1")
	}
}
