package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultLogDir = "logs"

func sanitizeTag(tag string) string {
	var b strings.Builder
	for _, r := range tag {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// logBaseName is <cfg>_<date>_<time>[_<tag>] without .csv or collision suffix.
func logBaseName(cfgPath, tag string, now time.Time) string {
	stem := strings.TrimSuffix(filepath.Base(cfgPath), filepath.Ext(cfgPath))
	base := stem + "_" + now.Format("2006-01-02_15-04-05")
	if t := sanitizeTag(tag); t != "" {
		base += "_" + t
	}
	return base
}

// openCSV opens the CSV sink. Empty outFlag uses dir with a unique name and
// O_EXCL create. Explicit paths append. "-" is stdout.
func openCSV(outFlag, cfgPath, tag, dir string, now time.Time) (io.Writer, func() error, string, error) {
	if outFlag == "-" {
		return os.Stdout, nil, "", nil
	}
	if outFlag != "" {
		f, err := os.OpenFile(outFlag, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, nil, "", err
		}
		return f, f.Close, outFlag, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, "", fmt.Errorf("%s: %w", dir, err)
	}
	base := logBaseName(cfgPath, tag, now)
	path := filepath.Join(dir, base+".csv")
	for n := 2; ; n++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			return f, f.Close, path, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, nil, "", err
		}
		path = filepath.Join(dir, fmt.Sprintf("%s_%d.csv", base, n))
	}
}
