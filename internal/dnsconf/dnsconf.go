// Package dnsconf reads headscale's DNS settings and edits the JSON file named
// by dns.extra_records_path. It never writes headscale's config file and never
// restarts headscale: record changes reach headscale through the file watcher
// headscale runs on extra_records_path.
package dnsconf

import (
	"errors"
	"log"
	"os"

	"gopkg.in/yaml.v3"
)

// DefaultConfigPath is where headscale looks for its config when the panel has
// no HP_HEADSCALE_CONFIG set.
const DefaultConfigPath = "/etc/headscale/config.yaml"

// Record is one entry of headscale's extra records list.
type Record struct {
	Name  string `json:"name" yaml:"name"`
	Type  string `json:"type" yaml:"type"`
	Value string `json:"value" yaml:"value"`
}

// Settings is the read-only view of headscale's dns section.
type Settings struct {
	MagicDNS         bool                `json:"magic_dns"`
	BaseDomain       string              `json:"base_domain"`
	OverrideLocalDNS bool                `json:"override_local_dns"`
	Nameservers      []string            `json:"nameservers"`
	SplitDNS         map[string][]string `json:"split_dns"`
	SearchDomains    []string            `json:"search_domains"`
}

// Status is what the DNS page shows.
type Status struct {
	Available        bool     `json:"available"`
	Error            string   `json:"error,omitempty"`
	Settings         Settings `json:"settings"`
	InlineRecords    []Record `json:"inline_records"`
	ExtraRecordsPath string   `json:"extra_records_path"`
	Records          []Record `json:"records"`
	Editable         bool     `json:"editable"`
	RecordsError     string   `json:"records_error,omitempty"`
}

// Sentinel errors mapped to HTTP statuses by the web layer.
var (
	ErrNoRecordsPath = errors.New("headscale's dns.extra_records_path is not set")
	ErrNotWritable   = errors.New("the DNS records file is not writable by the panel")
)

type headscaleDNS struct {
	MagicDNS         bool   `yaml:"magic_dns"`
	BaseDomain       string `yaml:"base_domain"`
	OverrideLocalDNS bool   `yaml:"override_local_dns"`
	Nameservers      struct {
		Global []string            `yaml:"global"`
		Split  map[string][]string `yaml:"split"`
	} `yaml:"nameservers"`
	SearchDomains    []string `yaml:"search_domains"`
	ExtraRecords     []Record `yaml:"extra_records"`
	ExtraRecordsPath string   `yaml:"extra_records_path"`
}

type headscaleConfig struct {
	DNS headscaleDNS `yaml:"dns"`
}

// Manager resolves the config and records paths and reads them on demand.
type Manager struct {
	configPath      string
	recordsOverride string
}

// New returns a manager. configPath may be empty to try the default path;
// recordsOverride, when set, replaces dns.extra_records_path from the config.
func New(configPath, recordsOverride string) *Manager {
	return &Manager{configPath: configPath, recordsOverride: recordsOverride}
}

func (m *Manager) resolvedConfigPath() string {
	if m.configPath != "" {
		return m.configPath
	}
	if _, err := os.Stat(DefaultConfigPath); err == nil {
		return DefaultConfigPath
	}
	return ""
}

func (m *Manager) readConfig() (headscaleDNS, string, error) {
	path := m.resolvedConfigPath()
	if path == "" {
		return headscaleDNS{}, "", errors.New("headscale config not found")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return headscaleDNS{}, path, errors.New("headscale config not found")
		}
		log.Printf("read headscale config %s: %v", path, err)
		return headscaleDNS{}, path, errors.New("cannot read the headscale config")
	}
	var cfg headscaleConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		log.Printf("parse headscale config %s: %v", path, err)
		return headscaleDNS{}, path, errors.New("cannot parse the headscale config")
	}
	return cfg.DNS, path, nil
}

// recordsPath resolves the records file path for the status and save calls.
func (m *Manager) recordsPath(dns headscaleDNS) string {
	if m.recordsOverride != "" {
		return m.recordsOverride
	}
	return dns.ExtraRecordsPath
}

// Status reads the headscale config and the records file.
func (m *Manager) Status() Status {
	dns, _, err := m.readConfig()
	if err != nil {
		return Status{Error: err.Error(), InlineRecords: []Record{}, Records: []Record{}}
	}
	status := Status{
		Available: true,
		Settings: Settings{
			MagicDNS:         dns.MagicDNS,
			BaseDomain:       dns.BaseDomain,
			OverrideLocalDNS: dns.OverrideLocalDNS,
			Nameservers:      nonNil(dns.Nameservers.Global),
			SplitDNS:         dns.Nameservers.Split,
			SearchDomains:    nonNil(dns.SearchDomains),
		},
		InlineRecords: nonNil(dns.ExtraRecords),
	}

	path := m.recordsPath(dns)
	status.ExtraRecordsPath = path
	if path == "" {
		status.Records = append([]Record{}, status.InlineRecords...)
		return status
	}

	records, err := readRecords(path)
	if err != nil {
		status.Records = []Record{}
		status.RecordsError = err.Error()
		return status
	}
	status.Records = records
	if err := writable(path); err != nil {
		status.RecordsError = err.Error()
		return status
	}
	status.Editable = true
	return status
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}
