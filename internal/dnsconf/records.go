package dnsconf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"regexp"
	"sort"
	"strings"
)

var recordNameRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// prepareRecords validates the records, resolves the target file and checks
// that it exists, is a regular file and is writable. It changes nothing.
func (m *Manager) prepareRecords(records []Record) (string, os.FileMode, []Record, error) {
	if err := ValidateRecords(records); err != nil {
		return "", 0, nil, err
	}
	dns, _, err := m.readConfig()
	if err != nil {
		return "", 0, nil, err
	}
	path := m.recordsPath(dns)
	if path == "" {
		return "", 0, nil, ErrNoRecordsPath
	}
	info, err := os.Stat(path)
	if err != nil {
		log.Printf("stat DNS records file %s: %v", path, err)
		return "", 0, nil, errors.New("the DNS records file is missing or unreadable")
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", 0, nil, errors.New("the DNS records path is not a regular file")
	}
	if err := writable(path); err != nil {
		return "", 0, nil, err
	}
	clean := make([]Record, 0, len(records))
	for _, record := range records {
		clean = append(clean, Record{
			Name:  strings.TrimSpace(record.Name),
			Type:  strings.ToUpper(strings.TrimSpace(record.Type)),
			Value: strings.TrimSpace(record.Value),
		})
	}
	sort.Slice(clean, func(i, j int) bool {
		if clean[i].Name != clean[j].Name {
			return clean[i].Name < clean[j].Name
		}
		return clean[i].Type < clean[j].Type
	})
	return path, info.Mode().Perm(), clean, nil
}

// CheckRecords runs every validation SaveRecords would run, including file
// writability, and returns the sorted records that would be written without
// touching the file.
func (m *Manager) CheckRecords(records []Record) ([]Record, error) {
	_, _, clean, err := m.prepareRecords(records)
	if err != nil {
		return nil, err
	}
	return clean, nil
}

// SaveRecords validates and writes the records file. It refuses when
// extra_records_path is unset or the file is missing or not writable.
func (m *Manager) SaveRecords(records []Record) error {
	path, mode, clean, err := m.prepareRecords(records)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, mode); err != nil {
		log.Printf("write DNS records file %s: %v", path, err)
		return errors.New("cannot write the DNS records file")
	}
	return nil
}

// ValidateRecords checks the shape headscale accepts: A and AAAA only.
func ValidateRecords(records []Record) error {
	if len(records) > 500 {
		return errors.New("at most 500 records")
	}
	seen := map[string]bool{}
	for _, raw := range records {
		name := strings.TrimSpace(raw.Name)
		kind := strings.ToUpper(strings.TrimSpace(raw.Type))
		value := strings.TrimSpace(raw.Value)
		if name == "" || len(name) > 253 || !recordNameRE.MatchString(name) {
			return fmt.Errorf("%q is not a valid DNS name", raw.Name)
		}
		switch kind {
		case "A":
			if strings.Contains(value, ":") || net.ParseIP(value) == nil || net.ParseIP(value).To4() == nil {
				return fmt.Errorf("%q is not an IPv4 address", raw.Value)
			}
		case "AAAA":
			if !strings.Contains(value, ":") || net.ParseIP(value) == nil {
				return fmt.Errorf("%q is not an IPv6 address", raw.Value)
			}
		default:
			return fmt.Errorf("record type %q is not supported; use A or AAAA", raw.Type)
		}
		key := strings.ToLower(name) + "|" + kind
		if seen[key] {
			return fmt.Errorf("%s already has an %s record", name, kind)
		}
		seen[key] = true
	}
	return nil
}

func readRecords(path string) ([]Record, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Printf("read DNS records file %s: %v", path, err)
		return nil, errors.New("cannot read the DNS records file")
	}
	if strings.TrimSpace(string(raw)) == "" {
		return []Record{}, nil
	}
	var records []Record
	if err := json.Unmarshal(raw, &records); err != nil {
		log.Printf("parse DNS records file %s: %v", path, err)
		return nil, errors.New("the DNS records file is not a JSON array of records")
	}
	if records == nil {
		records = []Record{}
	}
	return records, nil
}

func writable(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return ErrNotWritable
		}
		log.Printf("open DNS records file %s: %v", path, err)
		return errors.New("the DNS records file is not writable by the panel")
	}
	return file.Close()
}
