package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The PO筆記 tab searches and shows a folder of Markdown notes, read only. The folder is in
// <dir>\po-notes.txt; it is private, so nothing of it belongs in this repository.

const notesMaxItems = 100

var (
	noteName    = regexp.MustCompile(`^\d{3}_[^\\/:]*\.md$`)
	noteImage   = regexp.MustCompile(`(?i)^[^\\/:]+\.(png|jpe?g)$`)
	noteTitle   = regexp.MustCompile(`(?m)^# (.*)`)
	notePurpose = regexp.MustCompile(`\*\*語意用途\*\*：(.*)`)
)

// readNotesDir reads "dir=" from po-notes.txt; "" when it is not set.
func readNotesDir(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "po-notes.txt"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		if key, val, _ := strings.Cut(line, "="); strings.TrimSpace(key) == "dir" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

type noteItem struct {
	File    string `json:"file"`
	Title   string `json:"title"`
	Purpose string `json:"purpose"`
	Line    string `json:"line"` // the first line that matches, when title and purpose do not
}

type noteList struct {
	Configured bool        `json:"configured"`
	Total      int         `json:"total"` // matches, also those past notesMaxItems
	Items      []noteItem  `json:"items"`
	Groups     []noteGroup `json:"groups"` // every note by subject, only when nothing is searched
	Error      string      `json:"error"`
}

type noteGroup struct {
	Name     string     `json:"name"`
	Items    []noteItem `json:"items"`
	keywords []string
}

type note struct {
	noteItem
	text string
	mod  time.Time
	size int64
}

// notesBoard keeps the notes in memory and reads again only the files that changed.
type notesBoard struct {
	dir   string
	mu    sync.Mutex
	notes map[string]note // by full path
}

// load returns the notes in file name order.
func (b *notesBoard) load(folder string) ([]note, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	list, seen := []note{}, map[string]note{}
	for _, e := range entries {
		if e.IsDir() || !noteName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // deleted meanwhile
		}
		path := filepath.Join(folder, e.Name())
		n, ok := b.notes[path]
		if !ok || !n.mod.Equal(info.ModTime()) || n.size != info.Size() {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			n = note{noteItem{File: e.Name(), Title: e.Name()}, string(data), info.ModTime(), info.Size()}
			if m := noteTitle.FindStringSubmatch(n.text); m != nil {
				n.Title = strings.TrimSpace(m[1])
			}
			if m := notePurpose.FindStringSubmatch(n.text); m != nil {
				n.Purpose = strings.TrimSpace(m[1])
			}
		}
		seen[path] = n
		list = append(list, n)
	}
	b.notes = seen
	return list, nil
}

func hasAll(s string, words []string) bool {
	s = strings.ToLower(s)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(s, w) })
}

// readNoteGroups reads <dir>\po-groups.txt: one "group=keyword,keyword" per line, # for comments.
func readNoteGroups(dir string) []noteGroup {
	data, err := os.ReadFile(filepath.Join(dir, "po-groups.txt"))
	if err != nil {
		return nil
	}
	var groups []noteGroup
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		name, list, _ := strings.Cut(strings.TrimSpace(line), "=")
		g := noteGroup{Name: strings.TrimSpace(name)}
		for _, k := range strings.Split(list, ",") {
			if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
				g.keywords = append(g.keywords, k)
			}
		}
		if g.Name != "" && !strings.HasPrefix(g.Name, "#") && len(g.keywords) > 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

// wordAt returns where keyword k stands in s, or -1. A Latin letter next to it makes it part of
// another word (PR in PRICE); so does a character of joined.
func wordAt(s, k, joined string) int {
	part := func(c byte) bool { return c >= 'a' && c <= 'z' || strings.IndexByte(joined, c) >= 0 }
	for from := 0; ; {
		i := strings.Index(s[from:], k)
		if i < 0 {
			return -1
		}
		i += from
		end := i + len(k)
		if !(part(k[0]) && i > 0 && part(s[i-1])) && !(part(k[len(k)-1]) && end < len(s) && part(s[end])) {
			return i
		}
		from = end
	}
}

// groupNotes puts each note in the group whose keyword comes first in its title, or else in its
// purpose. In a purpose PO_LINES_ALL is a table name and says nothing about the subject.
func groupNotes(notes []note, groups []noteGroup) []noteGroup {
	first := func(s, joined string) int {
		s = strings.ToLower(s)
		best, at := -1, len(s)
		for i, g := range groups {
			for _, k := range g.keywords {
				if p := wordAt(s, k, joined); p >= 0 && p < at {
					best, at = i, p
				}
			}
		}
		return best
	}
	other := noteGroup{Name: "其他"}
	for _, n := range notes {
		i := first(n.Title, "")
		if i < 0 {
			i = first(n.Purpose, "_0123456789")
		}
		if i < 0 {
			other.Items = append(other.Items, n.noteItem)
		} else {
			groups[i].Items = append(groups[i].Items, n.noteItem)
		}
	}
	return slices.DeleteFunc(append(groups, other), func(g noteGroup) bool { return len(g.Items) == 0 })
}

// search lists the notes that contain every word of q: matches in the title first, then in the purpose, then in the text.
func (b *notesBoard) search(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := noteList{Items: []noteItem{}}
	defer func() { json.NewEncoder(w).Encode(&reply) }()
	folder := readNotesDir(b.dir)
	if folder == "" {
		return
	}
	reply.Configured = true
	notes, err := b.load(folder)
	if err != nil {
		reply.Error = err.Error()
		return
	}
	words := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
	if len(words) == 0 {
		if groups := readNoteGroups(b.dir); len(groups) > 0 {
			reply.Total, reply.Groups = len(notes), groupNotes(notes, groups)
		}
		return
	}
	var ranked [3][]noteItem
	for _, n := range notes {
		switch {
		case hasAll(n.Title, words):
			ranked[0] = append(ranked[0], n.noteItem)
		case hasAll(n.Title+"\n"+n.Purpose, words):
			ranked[1] = append(ranked[1], n.noteItem)
		case hasAll(n.text, words):
			for _, line := range strings.Split(n.text, "\n") {
				if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(strings.ToLower(line), w) }) {
					n.Line = strings.TrimSpace(line)
					if long := []rune(n.Line); len(long) > 120 {
						n.Line = string(long[:120]) + "…"
					}
					break
				}
			}
			ranked[2] = append(ranked[2], n.noteItem)
		}
	}
	items := slices.Concat(ranked[0], ranked[1], ranked[2])
	reply.Total = len(items)
	reply.Items = append(reply.Items, items[:min(len(items), notesMaxItems)]...)
}

// page serves /note/<file>.md as a rendered page, with ?raw=1 as text, and the pictures in /note/images/.
func (b *notesBoard) page(w http.ResponseWriter, r *http.Request) {
	folder, name := readNotesDir(b.dir), strings.TrimPrefix(r.URL.Path, "/note/")
	image, isImage := strings.CutPrefix(name, "images/")
	if folder == "" || (isImage && !noteImage.MatchString(image)) || (!isImage && !noteName.MatchString(name)) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(folder, filepath.FromSlash(name))
	if !fileExists(full) {
		http.NotFound(w, r)
		return
	}
	if !isImage && r.URL.Query().Get("raw") == "" {
		serveMdPage(w)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, _ := f.Stat()
	if !isImage {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.Header().Set("Content-Security-Policy", docSandboxCSP)
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
