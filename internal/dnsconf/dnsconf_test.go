package dnsconf

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dir, recordsPath string) string {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	content := `dns:
  magic_dns: true
  base_domain: example.com
  override_local_dns: true
  nameservers:
    global:
      - 1.1.1.1
    split:
      corp.example.com:
        - 10.0.0.53
  search_domains:
    - corp.example.com
  extra_records:
    - name: inline.example.com
      type: A
      value: 100.64.0.9
`
	if recordsPath != "" {
		content += "  extra_records_path: " + recordsPath + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStatusAndSaveRecords(t *testing.T) {
	dir := t.TempDir()
	recordsPath := filepath.Join(dir, "extra-records.json")
	if err := os.WriteFile(recordsPath, []byte(`[{"name":"grafana.example.com","type":"A","value":"100.64.0.3"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(writeConfig(t, dir, recordsPath), "")
	status := m.Status()
	if !status.Available || !status.Editable || status.ExtraRecordsPath != recordsPath {
		t.Fatalf("status = %+v", status)
	}
	if !status.Settings.MagicDNS || status.Settings.BaseDomain != "example.com" || len(status.Settings.Nameservers) != 1 {
		t.Fatalf("settings = %+v", status.Settings)
	}
	if status.Settings.SplitDNS["corp.example.com"][0] != "10.0.0.53" {
		t.Fatalf("split dns = %+v", status.Settings.SplitDNS)
	}
	if len(status.Records) != 1 || status.Records[0].Name != "grafana.example.com" {
		t.Fatalf("records = %+v", status.Records)
	}
	if len(status.InlineRecords) != 1 || status.InlineRecords[0].Name != "inline.example.com" {
		t.Fatalf("inline records = %+v", status.InlineRecords)
	}

	err := m.SaveRecords([]Record{
		{Name: "z.example.com", Type: "A", Value: "100.64.0.4"},
		{Name: "a.example.com", Type: "AAAA", Value: "fd7a:115c:a1e0::9"},
		{Name: "a.example.com", Type: "A", Value: "100.64.0.5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(recordsPath)
	if err != nil {
		t.Fatal(err)
	}
	var written []Record
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if len(written) != 3 || written[0].Name != "a.example.com" || written[0].Type != "A" || written[1].Type != "AAAA" || written[2].Name != "z.example.com" {
		t.Fatalf("written = %+v\n%s", written, raw)
	}
}

func TestValidation(t *testing.T) {
	bad := [][]Record{
		{{Name: "x.example.com", Type: "CNAME", Value: "example.com"}},
		{{Name: "x.example.com", Type: "A", Value: "fd7a::1"}},
		{{Name: "x.example.com", Type: "AAAA", Value: "100.64.0.1"}},
		{{Name: "x.example.com", Type: "A", Value: "not-an-ip"}},
		{{Name: "-bad.example.com", Type: "A", Value: "100.64.0.1"}},
		{
			{Name: "x.example.com", Type: "A", Value: "100.64.0.1"},
			{Name: "X.example.com", Type: "A", Value: "100.64.0.2"},
		},
	}
	for _, records := range bad {
		if err := ValidateRecords(records); err == nil {
			t.Errorf("ValidateRecords(%+v) passed", records)
		}
	}
	if err := ValidateRecords([]Record{{Name: "x.example.com", Type: "a", Value: "100.64.0.1"}}); err != nil {
		t.Errorf("lowercase type should be accepted: %v", err)
	}
}

func TestUnsetAndUnwritable(t *testing.T) {
	dir := t.TempDir()
	noPath := New(writeConfig(t, dir, ""), "")
	status := noPath.Status()
	if !status.Available || status.Editable || status.ExtraRecordsPath != "" {
		t.Fatalf("status without path = %+v", status)
	}
	if len(status.Records) != 1 || status.Records[0].Name != "inline.example.com" {
		t.Fatalf("inline fallback = %+v", status.Records)
	}
	if err := noPath.SaveRecords(nil); !errors.Is(err, ErrNoRecordsPath) {
		t.Fatalf("SaveRecords without path = %v", err)
	}

	recordsPath := filepath.Join(dir, "locked.json")
	if err := os.WriteFile(recordsPath, []byte("[]"), 0o400); err != nil {
		t.Fatal(err)
	}
	locked := New(writeConfig(t, dir, recordsPath), "")
	status = locked.Status()
	if status.Editable || !strings.Contains(status.RecordsError, "not writable") || strings.Contains(status.RecordsError, dir) {
		t.Fatalf("locked status = %+v", status)
	}
	if err := locked.SaveRecords(nil); !errors.Is(err, ErrNotWritable) || strings.Contains(err.Error(), dir) {
		t.Fatalf("SaveRecords on locked file = %v", err)
	}
}

func TestMissingConfig(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	m := New(missing, "")
	status := m.Status()
	if status.Available || status.Error == "" || strings.Contains(status.Error, missing) {
		t.Fatalf("missing config status = %+v", status)
	}
}

func TestCheckRecordsDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	recordsPath := filepath.Join(dir, "extra-records.json")
	original := `[{"name":"old.example.com","type":"A","value":"100.64.0.3"}]`
	if err := os.WriteFile(recordsPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(writeConfig(t, dir, recordsPath), "")
	clean, err := m.CheckRecords([]Record{
		{Name: " z.example.com ", Type: "a", Value: " 100.64.0.9 "},
		{Name: "a.example.com", Type: "AAAA", Value: "fd7a::1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(clean) != 2 || clean[0].Name != "a.example.com" || clean[1].Name != "z.example.com" || clean[1].Type != "A" || clean[1].Value != "100.64.0.9" {
		t.Fatalf("clean records = %+v", clean)
	}
	data, err := os.ReadFile(recordsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("CheckRecords modified the file: %s", data)
	}
	if _, err := m.CheckRecords([]Record{{Name: "bad", Type: "MX", Value: "x"}}); err == nil {
		t.Fatal("CheckRecords accepted an invalid record")
	}
	if err := os.Chmod(recordsPath, 0o444); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CheckRecords([]Record{{Name: "a.example.com", Type: "A", Value: "100.64.0.9"}}); !errors.Is(err, ErrNotWritable) {
		t.Fatalf("unwritable CheckRecords = %v, want ErrNotWritable", err)
	}
}
