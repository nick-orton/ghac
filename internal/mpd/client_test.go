package mpd

import "testing"

func TestSortDirEntries(t *testing.T) {
	entries := []DirEntry{
		{Name: "ZZ Top", Path: "ZZ Top", IsDir: true},
		{Name: "02-track.flac", Path: "02-track.flac", IsDir: false},
		{Name: "Beatles", Path: "Beatles", IsDir: true},
		{Name: "01-track.flac", Path: "01-track.flac", IsDir: false},
		{Name: "abbey", Path: "abbey", IsDir: true},
		{Name: "Abbey", Path: "Abbey", IsDir: true},
		{Name: "Miles Davis", Path: "Miles Davis", IsDir: true},
	}

	sortDirEntries(entries)

	want := []struct {
		name  string
		isDir bool
	}{
		{"Abbey", true},
		{"abbey", true},
		{"Beatles", true},
		{"Miles Davis", true},
		{"ZZ Top", true},
		{"01-track.flac", false},
		{"02-track.flac", false},
	}

	if len(entries) != len(want) {
		t.Fatalf("len(entries) = %d, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].Name != w.name || entries[i].IsDir != w.isDir {
			t.Errorf("entries[%d] = {%q, isDir=%v}, want {%q, isDir=%v}",
				i, entries[i].Name, entries[i].IsDir, w.name, w.isDir)
		}
	}
}
