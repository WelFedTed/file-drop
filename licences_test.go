package main

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// go-qrcode's licence is a condition of shipping it: the page has to carry its
// copyright and permission notice whole, not a summary of them.
func TestLicencesPageCarriesTheQRCodeNotice(t *testing.T) {
	settingsFor(t, t.TempDir())

	rec := httptest.NewRecorder()
	serveLicences(rec, httptest.NewRequest(http.MethodGet, "http://localhost:8080/licences", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/licences answered %d", rec.Code)
	}
	page := html.UnescapeString(rec.Body.String())
	for _, want := range []string{
		"Copyright (c) 2014 Tom Harwood",
		"Permission is hereby granted, free of charge",
		"The above copyright notice and this permission notice shall be included",
		`THE SOFTWARE IS PROVIDED "AS IS"`,
		"github.com/skip2/go-qrcode",
		"Bashful Buck",
		// Go's own, which every Go binary needs to carry.
		"2009 The Go Authors",
		"Redistributions in binary form must reproduce the above copyright notice",
		"BSD 3-Clause License",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("/licences is missing %q", want)
		}
	}
}

// The page belongs with /host, on this machine and the LAN; the internet route
// stays limited to what a sender needs.
func TestLicencesStayOffTheInternetRoute(t *testing.T) {
	reached := false
	gate := publicGate("code", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))

	rec := httptest.NewRecorder()
	gate.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://example.test/licences?k=code", nil))
	if reached || rec.Code != http.StatusNotFound {
		t.Fatalf("/licences over the internet route: reached=%v, status %d", reached, rec.Code)
	}
}

// Reflowing the licences for the page must not lose, add or reorder a word:
// the notice has to travel whole.
func TestLicenceReflowKeepsEveryWord(t *testing.T) {
	for _, n := range thirdPartyNotices {
		var shown []string
		for _, b := range n.Blocks() {
			if b.Item {
				shown = append(shown, "*")
			}
			shown = append(shown, strings.Fields(b.Text)...)
		}
		if got, want := strings.Join(shown, " "), strings.Join(strings.Fields(n.Text), " "); got != want {
			t.Errorf("%s: the page's text differs from the licence file\n got: %.200s\nwant: %.200s", n.Name, got, want)
		}
	}
}

// Go's three conditions are a list with no blank lines between them; each
// has to stay an item of its own rather than run into one paragraph.
func TestGoLicenceConditionsStayApart(t *testing.T) {
	items := 0
	for _, b := range licenceBlocks(goLicence) {
		if b.Item {
			items++
		}
	}
	if items != 3 {
		t.Fatalf("Go's licence reflowed into %d list items, want 3", items)
	}
}
