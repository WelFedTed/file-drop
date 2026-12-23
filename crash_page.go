package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	_ "embed"
)

// Errors in the two pages' own scripts, which web/errors.js posts here.
//
// Anyone who can open a page can post to this, so nothing it is told is passed
// on: a report is put together from what is already known. The page has to be
// one of ours, the kind of error one that browsers have, each line a line of
// that page's script, and each function a name that appears in it.

//go:embed web/errors.js
var errorsJS string

// errorsHere marks where the script goes in a page: the line before the page's
// own <script>, with nothing in between that varies from one load to the next.
const errorsHere = "<!-- errors.js -->\n"

type scriptPage struct {
	html   string
	source string // as in the repository, which is what line numbers mean
	offset int    // from a line counted by errors.js to one in the source
	first  int    // the lines the page's own script covers
	last   int
}

var scriptPages = map[string]scriptPage{
	"index": newScriptPage("index", string(indexHTML)),
	"host":  newScriptPage("host", hostHTMLSrc),
}

func newScriptPage(name, source string) scriptPage {
	before, after, ok := strings.Cut(source, errorsHere)
	if !ok {
		return scriptPage{html: source, source: source}
	}
	script := strings.NewReplacer("{{page}}", name, "{{version}}", version).Replace(errorsJS)

	marker := strings.Count(before, "\n") + 1 // the line errorsHere is on
	anchor, _, _ := strings.Cut(script, "var here =")
	p := scriptPage{
		html:   before + script + after,
		source: source,
		// The script's lines stand in for the one marker line, and errors.js
		// counts from its own line, some way down them.
		offset: marker + strings.Count(anchor, "\n") - (strings.Count(script, "\n") - 1),
		first:  marker + 1,
	}
	body, _, _ := strings.Cut(after, "</script>")
	p.last = p.first + strings.Count(body, "\n")
	return p
}

var pageErrors = map[string]bool{
	"Error": true, "TypeError": true, "ReferenceError": true, "RangeError": true,
	"SyntaxError": true, "URIError": true, "EvalError": true, "AggregateError": true,
	"AbortError": true, "DataCloneError": true, "InvalidStateError": true, "NetworkError": true,
	"NotAllowedError": true, "NotFoundError": true, "NotReadableError": true,
	"NotSupportedError": true, "QuotaExceededError": true, "SecurityError": true, "TimeoutError": true,
}

var scriptName = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)

type pageError struct {
	Page    string   `json:"page"`
	Version string   `json:"version"`
	Name    string   `json:"name"`
	Calls   [][2]any `json:"calls"`
}

func handlePageError(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var e pageError
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&e) == nil {
		if what, frames := readPageError(e); len(frames) > 0 {
			saveError("javascript", what, "", frames)
		}
	}
	// The same answer whatever came of it: the page has no use for another.
	w.WriteHeader(http.StatusNoContent)
}

func readPageError(e pageError) (what string, frames []crashFrame) {
	page, ok := scriptPages[e.Page]
	if !ok || e.Version != version { // a tab left open across an update
		return "", nil
	}
	what = "Error"
	if pageErrors[e.Name] {
		what = e.Name
	}
	for _, call := range e.Calls {
		counted, ok := call[1].(float64)
		line := int(counted) + page.offset
		if !ok || line < page.first || line > page.last || len(frames) >= crashMaxFrames {
			continue
		}
		frames = append(frames, crashFrame{
			Function: page.function(call[0]), File: crashModule + "web/" + e.Page + ".html", Line: line,
		})
	}
	return what, frames
}

// function is the last part of the name a browser gave a call - they write
// things like "async refresh" and "HTMLButtonElement.go.onclick" - if the page
// has such a name in it.
func (p scriptPage) function(v any) string {
	name, _ := v.(string)
	name = name[strings.LastIndexAny(name, " ./<")+1:]
	if len(name) > 60 || !scriptName.MatchString(name) || !strings.Contains(p.source, name) {
		return "(anonymous)"
	}
	return name
}
