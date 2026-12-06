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
