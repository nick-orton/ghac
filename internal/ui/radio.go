package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"ghac/internal/mpd"
)

type radioModalMode int

const (
	radioModalNone radioModalMode = iota
	radioModalAdd
	radioModalEdit
)

// radioScreen is the Radio tab. It displays internet radio stations stored as
// MPD stored playlists prefixed with "radio: " and supports tuning in, adding,
// editing, and deleting stations across all connected clients.
type radioScreen struct {
	listCursor
	stations   []mpd.RadioStation
	currentURL string      // URL of currently playing MPD track/stream
	mc         *mpd.Client // may be nil in tests; commands become no-ops

	// Add / Edit modal state
	modalMode  radioModalMode
	focusField int // 0 = Name, 1 = URL
	nameInput  []rune
	nameCursor int
	urlInput   []rune
	urlCursor  int
	editIndex  int
	modalErr   string

	// Delete confirmation state
	confirmDelete bool
	confirmMsg    string

	// Last MPD command or playback error shown at the bottom of View()
	statusErr string
}

func newRadioScreen(mc *mpd.Client, stations []mpd.RadioStation, currentURL string) radioScreen {
	return radioScreen{
		listCursor: newListCursor(6),
		stations:   stations,
		currentURL: currentURL,
		mc:         mc,
	}
}

// withStations replaces the station list, dismisses any stale delete
// confirmation, and clamps the cursor and viewport offset.
func (s radioScreen) withStations(stations []mpd.RadioStation) radioScreen {
	s.stations = stations
	s.confirmDelete = false
	s.confirmMsg = ""
	if len(stations) == 0 {
		s.cursor = 0
	} else if s.cursor >= len(stations) {
		s.cursor = len(stations) - 1
	}
	s.listCursor = s.clampOffset()
	return s
}

func (s radioScreen) withCurrentURL(url string) radioScreen {
	s.currentURL = url
	return s
}

func (s radioScreen) withHeight(h int) radioScreen {
	s.listCursor = s.listCursor.withHeight(h)
	return s
}

func (s radioScreen) Update(msg tea.Msg) (radioScreen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return s.withHeight(msg.Height), nil
	case mpd.MsgPlayerState:
		s = s.withCurrentURL(msg.Song.File)
		if msg.Error != "" {
			s.statusErr = "MPD: " + msg.Error
		} else if msg.Status == "play" {
			s.statusErr = ""
		}
		return s, nil
	case mpd.MsgRadioStationsChanged:
		return s.withStations(msg.Stations), nil
	case tea.KeyMsg:
		if s.modalMode != radioModalNone {
			return s.updateModal(msg)
		}
		if s.confirmDelete {
			return s.updateConfirmDelete(msg)
		}

		wasPendingG, wasPendingF, lc := s.capturePending()
		s.listCursor = lc

		if wasPendingF {
			key := msg.String()
			if len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= 'A' && key[0] <= 'Z') {
				s.listCursor = s.jumpToLetter(
					rune(strings.ToLower(key)[0]),
					func(i int) string { return s.stations[i].Name },
					len(s.stations),
				)
			}
			break
		}

		switch msg.String() {
		case "j":
			s.listCursor = s.moveDown(len(s.stations))
		case "k":
			s.listCursor = s.moveUp()
		case "G":
			s.listCursor = s.moveToEnd(len(s.stations))
		case "f":
			s.pendingF = true
		case "g":
			if wasPendingG {
				s.listCursor = s.moveToTop()
			} else {
				s.pendingG = true
			}
		case "ctrl+d":
			s.listCursor = s.halfPageDown(len(s.stations))
		case "ctrl+u":
			s.listCursor = s.halfPageUp()
		case "enter":
			if len(s.stations) > 0 && s.cursor < len(s.stations) {
				st := s.stations[s.cursor]
				s.statusErr = ""
				if s.mc != nil {
					if err := s.mc.PlayRadioStation(st.PlaylistName); err != nil {
						s.statusErr = err.Error()
						break
					}
				}
				s.currentURL = st.URL
			}
		case "a":
			s.modalMode = radioModalAdd
			s.focusField = 0
			s.nameInput = nil
			s.nameCursor = 0
			s.urlInput = nil
			s.urlCursor = 0
			s.modalErr = ""
		case "e":
			if len(s.stations) > 0 && s.cursor < len(s.stations) {
				st := s.stations[s.cursor]
				s.modalMode = radioModalEdit
				s.editIndex = s.cursor
				s.focusField = 0
				s.nameInput = []rune(st.Name)
				s.nameCursor = len(s.nameInput)
				s.urlInput = []rune(st.URL)
				s.urlCursor = len(s.urlInput)
				s.modalErr = ""
			}
		case "x":
			if len(s.stations) > 0 && s.cursor < len(s.stations) {
				st := s.stations[s.cursor]
				s.confirmDelete = true
				s.confirmMsg = fmt.Sprintf("Delete station %q? (y/n)", st.Name)
			}
		}
	}
	return s, nil
}

func (s radioScreen) updateConfirmDelete(msg tea.KeyMsg) (radioScreen, tea.Cmd) {
	switch msg.String() {
	case "y":
		s.confirmDelete = false
		s.confirmMsg = ""
		if len(s.stations) > 0 && s.cursor < len(s.stations) {
			st := s.stations[s.cursor]
			s.statusErr = ""
			if s.mc != nil {
				if err := s.mc.RemoveRadioStation(st.PlaylistName); err != nil {
					s.statusErr = err.Error()
					return s, nil
				}
			}
			next := make([]mpd.RadioStation, 0, len(s.stations)-1)
			next = append(next, s.stations[:s.cursor]...)
			next = append(next, s.stations[s.cursor+1:]...)
			s = s.withStations(next)
		}
	case "n", "esc":
		s.confirmDelete = false
		s.confirmMsg = ""
	}
	return s, nil
}

func (s radioScreen) updateModal(msg tea.KeyMsg) (radioScreen, tea.Cmd) {
	switch msg.String() {
	case "esc":
		s.closeModal()
		return s, nil
	case "tab", "shift+tab", "up", "down":
		s.focusField = 1 - s.focusField
		return s, nil
	case "enter":
		if s.focusField == 0 {
			s.focusField = 1
			return s, nil
		}
		return s.saveModal(), nil
	case "ctrl+s":
		return s.saveModal(), nil
	}

	buf, cur := s.activeField()
	switch msg.String() {
	case "left":
		if *cur > 0 {
			*cur--
		}
	case "right":
		if *cur < len(*buf) {
			*cur++
		}
	case "home", "ctrl+a":
		*cur = 0
	case "end", "ctrl+e":
		*cur = len(*buf)
	case "backspace":
		if *cur > 0 {
			*buf = append((*buf)[:*cur-1], (*buf)[*cur:]...)
			*cur--
			s.modalErr = ""
		}
	case "delete":
		if *cur < len(*buf) {
			*buf = append((*buf)[:*cur], (*buf)[*cur+1:]...)
			s.modalErr = ""
		}
	default:
		var runes []rune
		switch msg.Type {
		case tea.KeyRunes:
			runes = msg.Runes
		case tea.KeySpace:
			runes = []rune{' '}
		}
		if len(runes) > 0 {
			updated := make([]rune, 0, len(*buf)+len(runes))
			updated = append(updated, (*buf)[:*cur]...)
			updated = append(updated, runes...)
			updated = append(updated, (*buf)[*cur:]...)
			*buf = updated
			*cur += len(runes)
			s.modalErr = ""
		}
	}
	return s, nil
}

func (s *radioScreen) activeField() (*[]rune, *int) {
	if s.focusField == 0 {
		return &s.nameInput, &s.nameCursor
	}
	return &s.urlInput, &s.urlCursor
}

func (s *radioScreen) closeModal() {
	s.modalMode = radioModalNone
	s.focusField = 0
	s.nameInput = nil
	s.nameCursor = 0
	s.urlInput = nil
	s.urlCursor = 0
	s.modalErr = ""
}

func (s radioScreen) saveModal() radioScreen {
	name := strings.TrimSpace(string(s.nameInput))
	url := strings.TrimSpace(string(s.urlInput))

	if name == "" {
		s.modalErr = "Name is required"
		s.focusField = 0
		return s
	}
	if strings.Contains(name, "/") {
		s.modalErr = "Name cannot contain '/'"
		s.focusField = 0
		return s
	}
	if url == "" {
		s.modalErr = "URL is required"
		s.focusField = 1
		return s
	}

	// Reject duplicate station names.
	for i, st := range s.stations {
		if s.modalMode == radioModalEdit && i == s.editIndex {
			continue
		}
		if st.Name == name {
			s.modalErr = "Station already exists"
			s.focusField = 0
			return s
		}
	}

	plName := mpd.RadioPlaylistPrefix + name
	next := make([]mpd.RadioStation, len(s.stations))
	copy(next, s.stations)

	switch s.modalMode {
	case radioModalAdd:
		if s.mc != nil {
			if err := s.mc.AddRadioStation(name, url); err != nil {
				s.modalErr = err.Error()
				return s
			}
		}
		next = append(next, mpd.RadioStation{
			Name:         name,
			PlaylistName: plName,
			URL:          url,
		})
	case radioModalEdit:
		if s.editIndex >= 0 && s.editIndex < len(next) {
			old := next[s.editIndex]
			if s.mc != nil {
				if err := s.mc.UpdateRadioStation(old.PlaylistName, name, old.URL, url); err != nil {
					s.modalErr = err.Error()
					return s
				}
			}
			next[s.editIndex] = mpd.RadioStation{
				Name:         name,
				PlaylistName: plName,
				URL:          url,
			}
		}
	}

	sort.Slice(next, func(i, j int) bool {
		return strings.ToLower(next[i].Name) < strings.ToLower(next[j].Name)
	})
	s.stations = next
	for i, st := range s.stations {
		if st.Name == name {
			s.cursor = i
			break
		}
	}
	s.listCursor = s.clampOffset()
	s.closeModal()
	return s
}

func (s radioScreen) modalContent() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(renderInputLine("Name: ", s.nameInput, s.nameCursor, s.focusField == 0))
	b.WriteString("\n")
	b.WriteString(renderInputLine("URL:  ", s.urlInput, s.urlCursor, s.focusField == 1))
	b.WriteString("\n")
	if s.modalErr != "" {
		b.WriteString("  " + styleVolumeBarFillMuted.Render(s.modalErr) + "\n")
	}
	b.WriteString("\n")
	b.WriteString("  " + styleHelpDesc.Render("Tab: next field   Ctrl-S: save   Esc: cancel") + "\n")
	return b.String()
}

func renderInputLine(label string, buf []rune, cur int, focused bool) string {
	prefix := "  "
	if focused {
		prefix = symCursor
	}
	if focused {
		left := string(buf[:cur])
		right := string(buf[cur:])
		return prefix + styleTitle.Render(label) + left + "_" + right
	}
	return prefix + styleHelpDesc.Render(label) + string(buf)
}

func (s radioScreen) View() string {
	var b strings.Builder

	if len(s.stations) == 0 {
		b.WriteString(stylePlaceholder.Render("No radio stations. Press 'a' to add one."))
		b.WriteString("\n")
		return b.String()
	}

	start := s.offset
	end := start + s.viewportHeight()
	if end > len(s.stations) {
		end = len(s.stations)
	}
	for i := start; i < end; i++ {
		st := s.stations[i]
		isCursor := i == s.cursor
		isPlaying := st.URL != "" && st.URL == s.currentURL

		prefix := "  "
		if isCursor {
			prefix = symCursor
		}

		label := st.Name
		if st.URL != "" {
			label = st.Name + "  " + styleNavMeta.Render(st.URL)
		}

		var line string
		switch {
		case isPlaying:
			line = prefix + stylePlaylistCurrent.Render(st.Name)
			if st.URL != "" {
				line += "  " + styleNavMeta.Render(st.URL)
			}
		case isCursor:
			line = prefix + styleRowActive.Render(st.Name)
			if st.URL != "" {
				line += "  " + styleNavMeta.Render(st.URL)
			}
		default:
			line = prefix + label
		}

		b.WriteString(line)
		b.WriteString("\n")
	}

	if s.confirmDelete {
		b.WriteString("\n")
		b.WriteString(styleTitle.Render(s.confirmMsg))
		b.WriteString("\n")
	} else if s.statusErr != "" {
		b.WriteString("\n")
		b.WriteString(styleVolumeBarFillMuted.Render(s.statusErr))
		b.WriteString("\n")
	}

	return b.String()
}

// screen interface methods.
func (s radioScreen) update(msg tea.Msg) (screen, tea.Cmd) { return s.Update(msg) }
func (s radioScreen) hasPendingF() bool                    { return s.pendingF }
func (s radioScreen) capturesAllInput() bool {
	return s.modalMode != radioModalNone || s.confirmDelete
}
func (s radioScreen) activeModal() (title, content string, minWidth, maxWidth int, ok bool) {
	switch s.modalMode {
	case radioModalAdd:
		return "Add Station", s.modalContent(), 48, 72, true
	case radioModalEdit:
		return "Edit Station", s.modalContent(), 48, 72, true
	default:
		return "", "", 0, 0, false
	}
}
func (s radioScreen) tabTitle() string    { return "4:Radio" }
func (s radioScreen) screenTitle() string { return "Radio" }
