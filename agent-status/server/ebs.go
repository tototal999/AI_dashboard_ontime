package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The EBS程式查詢 tab reads the PROD snapshot and the LangGraph reports through query.py, the one
// allowed way into those databases. The path of query.py is in <dir>\ebs-query.txt.

const (
	ebsTimeout  = 60 * time.Second
	ebsListAge  = 30 * time.Minute // the snapshot itself is renewed twice a day
	ebsMaxItems = 100
	ebsMaxLines = 400 // source lines searched for the header comment
)

// ebsTypes are the object types of the list; a package is one object, spec and body together.
var ebsTypes = []string{"PROCEDURE", "FUNCTION", "PACKAGE", "TRIGGER", "VIEW"}

// ebsName also keeps quotes out of the SQL text, because query.py takes no bind variables.
var ebsName = regexp.MustCompile(`^[A-Z][A-Z0-9_$#]{0,29}$`)

// readEbs reads "script=" from ebs-query.txt; "" when it is not set.
func readEbs(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "ebs-query.txt"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		if key, val, _ := strings.Cut(line, "="); strings.TrimSpace(key) == "script" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

type ebsRows struct {
	Error  string  `json:"error"`
	Synced string  `json:"synced"`
	Rows   [][]any `json:"rows"`
}

func runEbsQuery(script, db, sql string) (*ebsRows, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ebsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python", script, db, sql)
	hideWindow(cmd)
	killTree(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("查詢超過 %d 秒沒有完成", int(ebsTimeout.Seconds()))
	}
	var v ebsRows
	if json.Unmarshal(out, &v) == nil { // query.py reports its own errors as JSON with exit code 1
		if v.Error != "" {
			return nil, errors.New(v.Error)
		}
		return &v, nil
	}
	if err == nil {
		err = errors.New("輸出不是 JSON")
	}
	return nil, fmt.Errorf("執行 query.py 失敗：%w", err)
}

type EbsObject struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	LastDDL string `json:"last_ddl"`
}

type ebsList struct {
	Configured bool        `json:"configured"`
	Synced     string      `json:"synced"`
	Total      int         `json:"total"` // matches, also those past ebsMaxItems
	Items      []EbsObject `json:"items"`
	Error      string      `json:"error"`
}

type ebsReport struct {
	Created string `json:"created"`
	Current bool   `json:"current"` // made from the same source as the snapshot
	Summary string `json:"summary"`
	Note    string `json:"note"`
}

type ebsDetail struct {
	Report      *ebsReport `json:"report"` // nil = no report
	ReportError string     `json:"report_error"`
	Header      string     `json:"header"`
	HeaderError string     `json:"header_error"`

	Registered      []ebsRegistered `json:"registered"`
	RegisteredError string          `json:"registered_error"`
	Concurrent      []ebsConcurrent `json:"concurrent"`
	ConcurrentError string          `json:"concurrent_error"`
	UsedBy          []ebsUse        `json:"used_by"`
	UsedError       string          `json:"used_error"`
}

// ebsRegistered is an entry of the custom program list. A package can have one per subprogram.
type ebsRegistered struct {
	Name   string `json:"name"` // as registered, for example "PKG.SUBPROGRAM" or "NAME:說明"
	Need   string `json:"need"`
	Note   string `json:"note"`
	IT     string `json:"it"`
	ITName string `json:"it_name"`
}

// ebsConcurrent is a concurrent program that runs the object.
type ebsConcurrent struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// ebsUse is an object whose code names this one.
type ebsUse struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
	Type  string `json:"type"`
}

// ebsPart is the whole text of one part: the spec and the body of a package are two parts.
type ebsPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ebsSource struct {
	Parts []ebsPart `json:"parts"`
	Error string    `json:"error"`
}

// ebsBoard keeps the object list, since reading it takes seconds.
type ebsBoard struct {
	dir    string
	run    func(script, db, sql string) (*ebsRows, error)
	mu     sync.Mutex
	all    []EbsObject
	synced string
	at     time.Time
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// objects returns the SUNON* programs of APPS. The lock is held while reading, so two
// requests do not read the list twice.
func (b *ebsBoard) objects(script string) ([]EbsObject, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.all != nil && time.Since(b.at) < ebsListAge {
		return b.all, b.synced, nil
	}
	res, err := b.run(script, "prod", "SELECT object_name, CASE object_type WHEN 'PACKAGE BODY' THEN 'PACKAGE' ELSE object_type END AS t,"+
		" MIN(status), MAX(last_ddl_time) FROM all_objects WHERE owner = 'APPS' AND object_name LIKE 'SUNON%'"+
		" AND object_type IN ('PACKAGE BODY','"+strings.Join(ebsTypes, "','")+"') GROUP BY 1, 2 ORDER BY 1 LIMIT 100000")
	if err != nil {
		return nil, "", err
	}
	all := make([]EbsObject, 0, len(res.Rows))
	for _, r := range res.Rows {
		if len(r) == 4 {
			all = append(all, EbsObject{text(r[0]), text(r[1]), text(r[2]), text(r[3])})
		}
	}
	b.all, b.synced, b.at = all, res.Synced, time.Now()
	return b.all, b.synced, nil
}

// search lists the programs whose name contains q: the exact name first, then names that start with q.
// With type set it lists only that type, and q may be empty.
func (b *ebsBoard) search(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := ebsList{Items: []EbsObject{}}
	defer func() { json.NewEncoder(w).Encode(reply) }()
	script := readEbs(b.dir)
	if script == "" {
		return
	}
	reply.Configured = true
	all, synced, err := b.objects(script)
	if err != nil {
		reply.Error = err.Error()
		return
	}
	reply.Synced = synced
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	typ := r.URL.Query().Get("type")
	if q == "" && typ == "" {
		return
	}
	rank := func(o EbsObject) int {
		switch {
		case o.Name == q:
			return 0
		case strings.HasPrefix(o.Name, q):
			return 1
		}
		return 2
	}
	for _, o := range all {
		if strings.Contains(o.Name, q) && (typ == "" || o.Type == typ) {
			reply.Items = append(reply.Items, o)
		}
	}
	slices.SortStableFunc(reply.Items, func(x, y EbsObject) int { return rank(x) - rank(y) })
	reply.Total = len(reply.Items)
	reply.Items = reply.Items[:min(reply.Total, ebsMaxItems)]
}

// asked reads the program that a request names; ok is false when the error is already sent.
func (b *ebsBoard) asked(w http.ResponseWriter, r *http.Request) (name, typ, script string, ok bool) {
	name, typ = r.URL.Query().Get("name"), r.URL.Query().Get("type")
	if !ebsName.MatchString(name) || !slices.Contains(ebsTypes, typ) {
		http.Error(w, "程式名稱或類型不正確", http.StatusBadRequest)
		return
	}
	if script = readEbs(b.dir); script == "" {
		http.Error(w, "沒有設定 ebs-query.txt", http.StatusNotFound)
		return
	}
	return name, typ, script, true
}

// source sends the whole source of one program.
func (b *ebsBoard) source(w http.ResponseWriter, r *http.Request) {
	name, typ, script, ok := b.asked(w, r)
	if !ok {
		return
	}
	reply := ebsSource{Parts: []ebsPart{}}
	res, err := b.run(script, "prod", fullSourceSQL(name, typ))
	if err != nil {
		reply.Error = err.Error()
	} else {
		var src strings.Builder
		for i, row := range res.Rows {
			src.WriteString(text(row[1]))
			if i == len(res.Rows)-1 || text(res.Rows[i+1][0]) != text(row[0]) {
				reply.Parts = append(reply.Parts, ebsPart{text(row[0]), src.String()})
				src.Reset()
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(reply)
}

func (b *ebsBoard) object(w http.ResponseWriter, r *http.Request) {
	name, typ, script, ok := b.asked(w, r)
	if !ok {
		return
	}
	d := ebsDetail{Registered: []ebsRegistered{}, Concurrent: []ebsConcurrent{}, UsedBy: []ebsUse{}}
	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		res, err := b.run(script, "prod_prgman", registeredSQL(name))
		if err != nil {
			d.RegisteredError = err.Error()
			return
		}
		for _, r := range res.Rows {
			if len(r) == 5 {
				d.Registered = append(d.Registered, ebsRegistered{text(r[0]), text(r[1]), text(r[2]), text(r[3]), text(r[4])})
			}
		}
	}()
	go func() {
		defer wg.Done()
		res, err := b.run(script, "prod_prgman", concurrentSQL(name))
		if err != nil {
			d.ConcurrentError = err.Error()
			return
		}
		for _, r := range res.Rows {
			if len(r) == 3 {
				d.Concurrent = append(d.Concurrent, ebsConcurrent{text(r[0]), text(r[1]), text(r[2]) == "Y"})
			}
		}
	}()
	go func() {
		defer wg.Done()
		res, err := b.run(script, "prod", usedSQL(name))
		if err != nil {
			d.UsedError = err.Error()
			return
		}
		for _, r := range res.Rows {
			if len(r) == 3 {
				d.UsedBy = append(d.UsedBy, ebsUse{text(r[0]), text(r[1]), text(r[2])})
			}
		}
	}()
	go func() {
		defer wg.Done()
		res, err := b.run(script, "analysis", reportSQL(name, typ))
		if err != nil {
			d.ReportError = err.Error()
		} else if len(res.Rows) > 0 && len(res.Rows[0]) == 4 {
			row := res.Rows[0]
			same, _ := row[1].(float64)
			d.Report = &ebsReport{text(row[0]), same == 1, text(row[2]), text(row[3])}
		}
	}()
	go func() {
		defer wg.Done()
		res, err := b.run(script, "prod", sourceSQL(name, typ))
		if err != nil {
			d.HeaderError = err.Error()
			return
		}
		// A package has its description in the spec; the body often starts with that of its first subprogram.
		var spec, body strings.Builder
		for _, row := range res.Rows {
			if len(row) != 2 {
				continue
			}
			if text(row[0]) == "PACKAGE BODY" {
				body.WriteString(text(row[1]))
			} else {
				spec.WriteString(text(row[1]))
			}
		}
		if d.Header = headerComment(spec.String()); d.Header == "" {
			d.Header = headerComment(body.String())
		}
	}()
	wg.Wait()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(d)
}

// reportSQL reads the newest report. LangGraph puts a line break between spec and body, so line
// breaks are left out of the comparison; for a view it adds a first line "VIEW <name> AS".
func reportSQL(name, typ string) string {
	current := "replace(a.source_code, char(10), '') = (SELECT replace(group_concat(text, ''), char(10), '') FROM" +
		" (SELECT text FROM prod.all_source WHERE owner = 'APPS' AND name = '" + name + "' ORDER BY type, line))"
	if typ == "VIEW" {
		current = "a.source_code = (SELECT 'VIEW ' || view_name || ' AS' || char(10) || text FROM prod.all_views" +
			" WHERE owner = 'APPS' AND view_name = '" + name + "')"
	}
	return "SELECT datetime(a.created_at, '+8 hours'), " + current + ", json_extract(a.result_json, '$.summary'), a.manual_note" +
		" FROM analyses a WHERE a.source_path = 'PROD:APPS." + name + "' ORDER BY a.created_at DESC, a.rowid DESC LIMIT 1"
}

// startsWithName is true when the column holds the name alone or followed by something that is not
// part of a name: the lists also have "PKG.SUBPROGRAM", "NAME:說明" and "NAME-說明".
func startsWithName(col, name string) string {
	col = "upper(trim(" + col + "))"
	return fmt.Sprintf("substr(%s, 1, %d) = '%s' AND substr(%s, %d, 1) NOT GLOB '[A-Z0-9_$#]'", col, len(name), name, col, len(name)+1)
}

func registeredSQL(name string) string {
	return "SELECT c.NAME, c.REQ_DESC, c.DESCRIPTION, c.IT_USER, u.DESCRIPTION FROM sunon_custom_all c" +
		" LEFT JOIN fnd_user u ON u.USER_NAME = c.IT_USER WHERE c.TYPE IN ('" + strings.Join(ebsTypes, "','") + "') AND " +
		startsWithName("c.NAME", name) + " ORDER BY c.NAME LIMIT 200"
}

// concurrentSQL finds the concurrent programs whose executable is a stored procedure (method I) with this name.
func concurrentSQL(name string) string {
	return "SELECT CONCURRENT_PROGRAM_NAME, USER_CONCURRENT_PROGRAM_NAME, ENABLED_FLAG FROM fnd_conc_programs" +
		" WHERE EXECUTION_METHOD_CODE = 'I' AND " + startsWithName("EXECUTION_FILE_NAME", name) +
		" ORDER BY ENABLED_FLAG DESC, 1 LIMIT 200"
}

// usedSQL lists the direct users of the object; a package's own body is not one of them.
func usedSQL(name string) string {
	return "SELECT DISTINCT owner, name, CASE type WHEN 'PACKAGE BODY' THEN 'PACKAGE' ELSE type END AS t FROM all_dependencies" +
		" WHERE referenced_owner = 'APPS' AND referenced_name = '" + name + "' AND NOT (owner = 'APPS' AND name = '" + name + "')" +
		" ORDER BY 2, 1, 3 LIMIT 2000"
}

func sourceSQL(name, typ string) string {
	if typ == "VIEW" {
		return "SELECT 'VIEW', substr(text, 1, 40000) FROM all_views WHERE owner = 'APPS' AND view_name = '" + name + "' LIMIT 1"
	}
	types := "'" + typ + "'"
	if typ == "PACKAGE" {
		types += ",'PACKAGE BODY'"
	}
	return fmt.Sprintf("SELECT type, text FROM all_source WHERE owner = 'APPS' AND name = '%s' AND type IN (%s) AND line <= %d ORDER BY type, line LIMIT %d",
		name, types, ebsMaxLines, 2*ebsMaxLines)
}

// fullSourceSQL reads every line; the longest program of PROD has about 9,000.
func fullSourceSQL(name, typ string) string {
	if typ == "VIEW" {
		return "SELECT 'VIEW', text FROM all_views WHERE owner = 'APPS' AND view_name = '" + name + "' LIMIT 1"
	}
	types := "'" + typ + "'"
	if typ == "PACKAGE" {
		types += ",'PACKAGE BODY'"
	}
	return "SELECT type, text FROM all_source WHERE owner = 'APPS' AND name = '" + name + "' AND type IN (" + types + ") ORDER BY type, line LIMIT 200000"
}

// disabledCode matches a comment that holds switched-off code, common inside views.
var disabledCode = regexp.MustCompile(`(?i)^\s*(?:[,(]|(?:select|case|when|and|or|from|where|union|with|begin|if|for|insert|update|delete|exists|decode|nvl|cursor)\b)`)

// codeStart matches the first line of real code; "--" lines after it explain a step, not the program.
var codeStart = regexp.MustCompile(`(?i)^\s*(?:begin|select|cursor)\b`)

// headerComment returns the first block comment of three lines or more that opens in the first
// 80 lines, or else the first run of "--" lines before the code. The comment marks are removed
// and ruler lines become blank lines.
func headerComment(src string) string {
	src = strings.ReplaceAll(src, "\r", "")
	for rest := src; ; {
		i := strings.Index(rest, "/*")
		if i < 0 || strings.Count(src[:len(src)-len(rest)+i], "\n") >= 80 {
			break
		}
		body, after, closed := strings.Cut(rest[i+2:], "*/")
		if !strings.HasPrefix(body, "+") {
			lines := cleanComment(strings.Split(body, "\n"))
			if len(lines) >= 3 && !disabledCode.MatchString(lines[0]) {
				if !closed {
					lines = append(lines, "…")
				}
				return strings.Join(lines, "\n")
			}
		}
		if !closed {
			break
		}
		rest = after
	}
	var run []string
	for _, line := range strings.Split(src, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "--") {
			run = append(run, strings.TrimPrefix(t, "--"))
		} else if len(run) > 0 || codeStart.MatchString(line) {
			break
		}
	}
	return strings.Join(cleanComment(run), "\n")
}

func cleanComment(lines []string) []string {
	out := []string{}
	indent := -1
	for _, line := range lines {
		line = strings.TrimRight(strings.ReplaceAll(line, "\t", "    "), " ")
		if strings.Trim(line, " =-*/_#") == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		if n := len(line) - len(strings.TrimLeft(line, " ")); indent < 0 || n < indent {
			indent = n
		}
		out = append(out, line)
	}
	for i, line := range out {
		if line != "" {
			out[i] = line[indent:]
		}
	}
	if len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
