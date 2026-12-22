package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

type UpdateInfo struct {
	Version, URL, Notes, SHA256 string
}

// parseRelease understands a GitHub "releases/latest" response or a plain manifest.
func parseRelease(b []byte) (*UpdateInfo, error) {
	var gh struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if json.Unmarshal(b, &gh) == nil && gh.Tag != "" {
		u := &UpdateInfo{Version: strings.TrimPrefix(gh.Tag, "v"), Notes: gh.Body}
		for _, a := range gh.Assets {
			if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
				u.URL = a.URL
				u.SHA256 = strings.TrimPrefix(a.Digest, "sha256:")
				break
			}
		}
		if u.URL == "" {
			return nil, errors.New("the latest release has no .exe attached")
		}
		return u, nil
	}
	var m struct {
		Version string `json:"version"`
		URL     string `json:"url"`
		Notes   string `json:"notes"`
		SHA256  string `json:"sha256"`
	}
	if err := json.Unmarshal(b, &m); err != nil || m.Version == "" || m.URL == "" {
		return nil, errors.New("the update info couldn't be read")
	}
	return &UpdateInfo{Version: strings.TrimPrefix(m.Version, "v"), URL: m.URL, Notes: m.Notes, SHA256: m.SHA256}, nil
}

// Updates are only ever downloaded over HTTPS from these hosts (GitHub Pages / GitHub releases).
var UpdateHosts = []string{"brokenv0lt.github.io", "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"}

func AllowedUpdateURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	for _, h := range UpdateHosts {
		if strings.EqualFold(u.Hostname(), h) {
			return true
		}
	}
	return false
}

// CheckUpdateInfo rejects anything we wouldn't safely install: wrong host, no checksum, odd version.
func CheckUpdateInfo(u *UpdateInfo) error {
	if !AllowedUpdateURL(u.URL) {
		return errors.New("the update isn't hosted on a trusted address")
	}
	if len(u.SHA256) != 64 || strings.Trim(strings.ToLower(u.SHA256), "0123456789abcdef") != "" {
		return errors.New("the update has no valid checksum")
	}
	for _, part := range strings.Split(u.Version, ".") {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return errors.New("the update's version number isn't valid")
		}
	}
	return nil
}
