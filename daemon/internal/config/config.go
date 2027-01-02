// Package config owns wharf.json: the single flat config file that is the
// whole persistent state of the tool (dev/architecture.md §6).
//
// The file is meant to be hand-edited (dev/design-principles.md §2), so
// marshalling is deliberately lossy in one direction only: keys that carry no
// meaning are omitted rather than written as nulls, and indentation is stable
// so a GUI write produces a readable diff against a hand-written file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/kreativ-anders/wharf-dev/daemon/internal/php"
)

// Config is the on-disk shape of config/wharf.json.
type Config struct {
	// Appearance is "light" or "dark"; absent means follow the system
	// (settings.feature, "Choosing light or dark appearance").
	Appearance string `json:"appearance,omitempty"`
	// Browser is the app every "Open" starts a project in; absent means the
	// system's default browser (settings.feature, "Choosing the browser
	// projects open in").
	Browser  string    `json:"browser,omitempty"`
	Services Services  `json:"services"`
	Projects []Project `json:"projects"`
}

// Appearances are the values Appearance may take; "system" is written as the
// key's absence.
var Appearances = []string{"system", "light", "dark"}

// Services holds the globally active service selections.
type Services struct {
	Webserver Webserver `json:"webserver"`
	PHP       PHP       `json:"php"`
}

// Webserver is the global webserver selection. A project may override it.
type Webserver struct {
	Active    string   `json:"active"`
	Available []string `json:"available"`
}

// PHP is the global PHP runtime selection.
type PHP struct {
	Version   string   `json:"version"`
	Available []string `json:"available"`
	// Paths locates versions that are not vendored under bin/php/<version> —
	// a PHP already installed on the machine that the tool adopted. The key is
	// absent for vendored builds, so a self-contained install writes no paths
	// at all and the file stays as short as dev/architecture.md §6 shows it.
	Paths map[string]string `json:"paths,omitempty"`
	// Hidden lists folders of PHP installs found on the machine that the user
	// hid from the picker. They belong to whatever installed them, so Wharf
	// passes over them rather than deleting them (php-runtime.feature,
	// "Hiding a PHP version found on the machine").
	Hidden []string `json:"hidden,omitempty"`
	// Terminal puts bin/path, whose php runs the global default version, on
	// the user's PATH (php-terminal.feature). Absent means off.
	Terminal bool `json:"terminal,omitempty"`
	// Updates is "Update PHP automatically" (php-runtime.feature). Absent means
	// on, so only switching it off is written.
	Updates *bool `json:"updates,omitempty"`
}

// UpdatesOn reports whether downloaded versions get patch releases.
func (p PHP) UpdatesOn() bool { return p.Updates == nil || *p.Updates }

// Project is one folder under www/. Override fields are pointers so that
// clearing an override removes the key from the file entirely, rather than
// leaving a null behind (app-configuration.feature, "Removing an override").
type Project struct {
	Name              string  `json:"name"`
	WebserverOverride *string `json:"webserver_override,omitempty"`
	PHPVersion        *string `json:"php_version,omitempty"`
	SSL               bool    `json:"ssl"`
	// Port is the loopback port the project's own webserver instance listens
	// on, when it has one. Persisted, so the front door keeps forwarding to
	// the same place across restarts.
	Port int `json:"port,omitempty"`
	// LANPort is the port the project was last shared on in the local
	// network. Persisted, so a phone's bookmark still works the next time
	// it is shared (sharing.feature, "A shared project keeps its port").
	LANPort int `json:"lan_port,omitempty"`
	// Path is the project's folder when it lives outside www/. Absent for a
	// folder in www/, which is found by name (project-folders.feature).
	Path string `json:"path,omitempty"`
	// Template is the config template whose rules the project's server block
	// carries; absent means none, and the webserver's own defaults apply
	// (config-templates.feature).
	Template string `json:"template,omitempty"`
}

// Default returns the config written on first run.
func Default() *Config {
	return &Config{
		Services: Services{
			Webserver: Webserver{Active: "nginx", Available: []string{"apache", "nginx"}},
			PHP:       PHP{Version: "8.3", Available: []string{"8.3"}},
		},
		Projects: []Project{},
	}
}

// Store reads and writes a single config file. All access is serialised; the
// daemon holds exactly one Store for the lifetime of the process.
type Store struct {
	path string

	// Created reports that Load wrote a fresh config because none existed.
	// First-run setup — detecting the PHP versions already on the machine —
	// keys off this.
	Created bool

	mu  sync.RWMutex
	cfg *Config
}

// Load opens the config at path, creating it with defaults if absent.
func Load(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.Created = true
		s.cfg = Default()
		if err := s.write(s.cfg); err != nil {
			return nil, err
		}
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := &Config{}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.normalise()
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.cfg = cfg
	return s, nil
}

// Path returns the file this store is backed by.
func (s *Store) Path() string { return s.path }

// Get returns a deep copy of the current config. Callers may mutate it freely.
func (s *Store) Get() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.clone()
}

// Update applies fn to a copy of the config and, if fn returns no error,
// persists the result atomically. The mutated copy is passed to fn so a failed
// update never leaves the in-memory config half-changed.
func (s *Store) Update(fn func(*Config) error) (*Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := s.cfg.clone()
	if err := fn(next); err != nil {
		return nil, err
	}
	next.normalise()
	if err := next.validate(); err != nil {
		return nil, err
	}
	if err := s.write(next); err != nil {
		return nil, err
	}
	s.cfg = next
	return next.clone(), nil
}

// Reload re-reads the file from disk, discarding the in-memory copy. Used by
// the file watcher so a hand-edit is picked up without restarting the daemon.
func (s *Store) Reload() (*Config, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg := &Config{}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	cfg.normalise()
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	return cfg.clone(), nil
}

// write persists cfg atomically: a temp file in the same directory, then a
// rename, so a crash mid-write cannot truncate a user's hand-edited config.
func (s *Store) write(cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".wharf-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// Project returns the named project and whether it exists.
func (c *Config) Project(name string) (Project, bool) {
	for _, p := range c.Projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}

// SetProject inserts or replaces a project by name.
func (c *Config) SetProject(p Project) {
	for i := range c.Projects {
		if c.Projects[i].Name == p.Name {
			c.Projects[i] = p
			return
		}
	}
	c.Projects = append(c.Projects, p)
}

// RemoveProject deletes a project by name, reporting whether it was present.
func (c *Config) RemoveProject(name string) bool {
	for i := range c.Projects {
		if c.Projects[i].Name == name {
			c.Projects = append(c.Projects[:i], c.Projects[i+1:]...)
			return true
		}
	}
	return false
}

// WebserverFor resolves the webserver a project is served by: its own
// override if set, otherwise the global active one
// (service-management.feature, "Per-project override takes precedence").
// OwnInstance reports whether a project needs a webserver instance of its
// own: only when it is pinned to a webserver that is not the active one. A
// project pinned to the active webserver is served by the global instance
// like any other (service-management.feature, "Choosing the active webserver
// for a project starts no second instance").
func (c *Config) OwnInstance(p Project) bool {
	return c.WebserverFor(p) != c.Services.Webserver.Active
}

func (c *Config) WebserverFor(p Project) string {
	if p.WebserverOverride != nil && *p.WebserverOverride != "" {
		return *p.WebserverOverride
	}
	return c.Services.Webserver.Active
}

// PHPVersionFor resolves the PHP version a project is served by
// (app-configuration.feature, "Overriding the PHP version for one project").
func (c *Config) PHPVersionFor(p Project) string {
	if p.PHPVersion != nil && *p.PHPVersion != "" {
		return *p.PHPVersion
	}
	return c.Services.PHP.Version
}

// normalise fills in anything a hand-edited file may have left out and drops
// overrides that are empty strings, so the rest of the daemon can assume the
// invariants without re-checking them.
func (c *Config) normalise() {
	def := Default()
	if c.Appearance != "light" && c.Appearance != "dark" {
		c.Appearance = ""
	}
	if c.Browser = strings.TrimSpace(c.Browser); c.Browser != "" {
		c.Browser = filepath.Clean(c.Browser)
	}
	if c.Services.Webserver.Active == "" {
		c.Services.Webserver.Active = def.Services.Webserver.Active
	}
	if len(c.Services.Webserver.Available) == 0 {
		c.Services.Webserver.Available = def.Services.Webserver.Available
	}
	if c.Services.PHP.Version == "" {
		c.Services.PHP.Version = def.Services.PHP.Version
	}
	if len(c.Services.PHP.Available) == 0 {
		c.Services.PHP.Available = []string{c.Services.PHP.Version}
	}
	if !slices.Contains(c.Services.Webserver.Available, c.Services.Webserver.Active) {
		c.Services.Webserver.Available = append(c.Services.Webserver.Available, c.Services.Webserver.Active)
	}
	if !slices.Contains(c.Services.PHP.Available, c.Services.PHP.Version) {
		c.Services.PHP.Available = append(c.Services.PHP.Available, c.Services.PHP.Version)
	}
	sort.Strings(c.Services.Webserver.Available)
	// INFO: Versions sort numerically, so that 8.10 lands after 8.9 rather than
	// before it.
	php.Sort(c.Services.PHP.Available)

	for v := range c.Services.PHP.Paths {
		if !slices.Contains(c.Services.PHP.Available, v) {
			delete(c.Services.PHP.Paths, v)
		}
	}
	if len(c.Services.PHP.Paths) == 0 {
		c.Services.PHP.Paths = nil
	}
	var hidden []string
	for _, dir := range c.Services.PHP.Hidden {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if dir = filepath.Clean(dir); !slices.Contains(hidden, dir) {
			hidden = append(hidden, dir)
		}
	}
	c.Services.PHP.Hidden = hidden

	if c.Projects == nil {
		c.Projects = []Project{}
	}
	for i := range c.Projects {
		p := &c.Projects[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Path = strings.TrimSpace(p.Path)
		p.Template = strings.TrimSpace(p.Template)
		if p.WebserverOverride != nil && strings.TrimSpace(*p.WebserverOverride) == "" {
			p.WebserverOverride = nil
		}
		if p.PHPVersion != nil && strings.TrimSpace(*p.PHPVersion) == "" {
			p.PHPVersion = nil
		}
	}
}

func (c *Config) clone() *Config {
	out := &Config{
		Appearance: c.Appearance,
		Browser:    c.Browser,
		Services: Services{
			Webserver: Webserver{
				Active:    c.Services.Webserver.Active,
				Available: append([]string(nil), c.Services.Webserver.Available...),
			},
			PHP: PHP{
				Version:   c.Services.PHP.Version,
				Available: append([]string(nil), c.Services.PHP.Available...),
				Paths:     clonePaths(c.Services.PHP.Paths),
				Hidden:    append([]string(nil), c.Services.PHP.Hidden...),
				Terminal:  c.Services.PHP.Terminal,
			},
		},
		Projects: make([]Project, len(c.Projects)),
	}
	if u := c.Services.PHP.Updates; u != nil {
		on := *u
		out.Services.PHP.Updates = &on
	}
	for i, p := range c.Projects {
		out.Projects[i] = p
		if p.WebserverOverride != nil {
			out.Projects[i].WebserverOverride = strptr(*p.WebserverOverride)
		}
		if p.PHPVersion != nil {
			out.Projects[i].PHPVersion = strptr(*p.PHPVersion)
		}
	}
	return out
}

// PHPPath returns where a version's binaries live, and whether the tool
// adopted it from the machine rather than vendoring it.
func (c *Config) PHPPath(version string) (string, bool) {
	p, ok := c.Services.PHP.Paths[version]
	return p, ok && p != ""
}

func clonePaths(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func strptr(s string) *string { return &s }

// projectNameRe is what a name must look like before it is joined into a path
// or written into a webserver config: no separator, no quote, no space, and
// nothing that ends a directive.
var projectNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// CheckProject reports why an entry cannot be served, or nil. The GUI and
// wharfctl only add names project.ValidateName accepts, so this guards a
// hand-edit: a name becomes a folder in www/, files in config/vhosts/ and
// data/certs/ — the ones Reset deletes — and a server_name line.
func CheckProject(p Project) error {
	if !projectNameRe.MatchString(p.Name) {
		return fmt.Errorf("project name %q cannot be used: it becomes a folder and a host name — "+
			"use letters, digits, dots, hyphens and underscores, starting with a letter or digit", p.Name)
	}
	if strings.ContainsAny(p.Path, "\"\r\n\x00") {
		return fmt.Errorf("the folder of %q, %q, holds a quote or a line break, which no webserver config "+
			"can name — rename the folder", p.Name, p.Path)
	}
	if p.Template != "" && !TemplateIDRe.MatchString(p.Template) {
		return fmt.Errorf("the config template of %q, %q, cannot be used: it names files in config/templates/ — "+
			"use lowercase letters, digits and hyphens, or remove the key", p.Name, p.Template)
	}
	return nil
}

// CheckFolder reports why no webserver can serve a folder by its path, or nil.
// Not part of CheckProject: that refuses the whole wharf.json, this one project.
func CheckFolder(path string) error {
	var bad string
	switch {
	case strings.Contains(path, "$"):
		// WARNING: nginx reads a variable, quoted or not, and has no escape: an
		// unknown one stops the front door, and every project with it.
		bad = "$"
	case strings.Contains(path, "{{"):
		bad = "{{"
	case filepath.Separator != '\\' && strings.Contains(path, `\`):
		bad = `\`
	default:
		return nil
	}
	return fmt.Errorf("the folder %s holds %q, which webserver configs give a meaning of its own — rename the folder", path, bad)
}

// TemplateIDRe is what a config template's id may look like: it becomes the
// start of a file name in config/templates/.
var TemplateIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// validate refuses a config the daemon could not serve safely.
func (c *Config) validate() error {
	for _, p := range c.Projects {
		if err := CheckProject(p); err != nil {
			return err
		}
	}
	return nil
}
