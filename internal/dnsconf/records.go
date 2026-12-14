package dnsconf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"regexp"
	"sort"
	"strings"
)

var recordNameRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// SaveRecords validates and writes the records file. It refuses when
// extra_records_path is unset or the file is missing or not writable.
func (m *Manager) SaveRecords(records []Record) error {
	if err := ValidateRecords(records); err != nil {
		return err
	}
	dns, _, err := m.readConfig()
	if err != nil {
		return err
	}
	path := m.recordsPath(dns)
	if path == "" {
		return ErrNoRecordsPath
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	if err := writable(path); err != nil {
		return err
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
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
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
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return []Record{}, nil
	}
	var records []Record
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("%s is not a JSON array of records: %w", path, err)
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
			return fmt.Errorf("%w: %s", ErrNotWritable, path)
		}
		return err
	}
	return file.Close()
}
