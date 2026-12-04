package config

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// KeyInfo describes a setting that `icore config` can read and write.
type KeyInfo struct {
	Name        string `json:"name"`
	Scope       string `json:"scope"` // "profile" or "global"
	Description string `json:"description"`
	Env         string `json:"env,omitempty"`
}

// Keys lists every setting, in display order.
var Keys = []KeyInfo{
	{"app_url", "profile", "iCORE app URL, e.g. https://icore-123.0.azure.databricksapps.com", "ICORE_APP_URL"},
	{"host", "profile", "Databricks workspace URL the app runs in (sign-in happens there)", "ICORE_HOST"},
	{"client_id", "profile", "OAuth client id used for browser sign-in (default databricks-cli)", "ICORE_OAUTH_CLIENT_ID"},
	{"domains", "profile", "default domain scope, comma separated (empty = all domains)", "ICORE_DOMAINS"},
	{"output", "profile", "default output format: table, json, yaml or jsonl", "ICORE_OUTPUT"},
	{"ca_cert", "profile", "PEM file with extra CA certificates (corporate TLS inspection)", "ICORE_CA_CERT"},
	{"default_profile", "global", "profile used when --profile and ICORE_PROFILE are not set", "ICORE_PROFILE"},
	{"update_check", "global", "check for new icore releases (true/false)", "ICORE_NO_UPDATE_NOTIFIER"},
}

// LookupKey finds a key by name.
func LookupKey(name string) (KeyInfo, bool) {
	for _, k := range Keys {
		if k.Name == name {
			return k, true
		}
	}
	return KeyInfo{}, false
}

func unknownKey(name string) error {
	names := make([]string, len(Keys))
	for i, k := range Keys {
		names[i] = k.Name
	}
	return fmt.Errorf("unknown setting %q (settings: %s)", name, strings.Join(names, ", "))
}

// Get returns a stored value ("" when unset) for a profile or global key.
func (f *File) Get(profile, key string) (string, error) {
	k, ok := LookupKey(key)
	if !ok {
		return "", unknownKey(key)
	}
	if k.Scope == "global" {
		switch key {
		case "default_profile":
			return f.DefaultProfile, nil
		case "update_check":
			if f.UpdateCheck == nil {
				return "", nil
			}
			return strconv.FormatBool(*f.UpdateCheck), nil
		}
	}
	p := f.Profiles[profile]
	switch key {
	case "app_url":
		return p.AppURL, nil
	case "host":
		return p.Host, nil
	case "client_id":
		return p.ClientID, nil
	case "domains":
		return strings.Join(p.Domains, ","), nil
	case "output":
		return p.Output, nil
	case "ca_cert":
		return p.CACert, nil
	}
	return "", unknownKey(key)
}

// Set validates and stores a value. An empty value is the same as Unset.
func (f *File) Set(profile, key, value string) error {
	k, ok := LookupKey(key)
	if !ok {
		return unknownKey(key)
	}
	value = strings.TrimSpace(value)
	if k.Scope == "global" {
		switch key {
		case "default_profile":
			if value != "" {
				if err := ValidateProfileName(value); err != nil {
					return err
				}
			}
			f.DefaultProfile = value
		case "update_check":
			if value == "" {
				f.UpdateCheck = nil
				return nil
			}
			b, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("update_check must be true or false")
			}
			f.UpdateCheck = &b
		}
		return nil
	}
	if err := ValidateProfileName(profile); err != nil {
		return err
	}
	if f.Profiles == nil {
		f.Profiles = map[string]Profile{}
	}
	p := f.Profiles[profile]
	var err error
	switch key {
	case "app_url":
		if value != "" {
			if value, err = NormalizeURL(value); err != nil {
				return err
			}
		}
		p.AppURL = value
	case "host":
		if value != "" {
			if value, err = NormalizeURL(value); err != nil {
				return err
			}
		}
		p.Host = value
	case "client_id":
		p.ClientID = value
	case "domains":
		list := SplitList(value)
		for _, d := range list {
			if err := ValidateDomain(d); err != nil {
				return err
			}
		}
		p.Domains = list
	case "output":
		if value != "" && !contains(OutputFormats, value) {
			return fmt.Errorf("output must be one of %s", strings.Join(OutputFormats, ", "))
		}
		p.Output = value
	case "ca_cert":
		if value != "" {
			if _, err := os.Stat(value); err != nil {
				return fmt.Errorf("ca_cert: %w", err)
			}
		}
		p.CACert = value
	}
	f.Profiles[profile] = p
	return nil
}

// Unset clears a value.
func (f *File) Unset(profile, key string) error { return f.Set(profile, key, "") }

// Entry is one row of `icore config list`.
type Entry struct {
	Profile string `json:"profile,omitempty"`
	Key     string `json:"key"`
	Value   string `json:"value"`
}

// List returns every stored value, globals first, then each profile.
func (f *File) List() []Entry {
	var out []Entry
	for _, k := range Keys {
		if k.Scope == "global" {
			if v, _ := f.Get("", k.Name); v != "" {
				out = append(out, Entry{Key: k.Name, Value: v})
			}
		}
	}
	names := f.ProfileNames()
	sort.Strings(names)
	for _, n := range names {
		for _, k := range Keys {
			if k.Scope == "profile" {
				if v, _ := f.Get(n, k.Name); v != "" {
					out = append(out, Entry{Profile: n, Key: k.Name, Value: v})
				}
			}
		}
	}
	return out
}
