package identity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The JSON store reads all of identity.json for every request, so the audit log
// lives beside it in an append-only file with one JSON entry per line.
//
// Two files cannot be written atomically. A transaction therefore first saves
// its entries inside identity.json, in AuditOutbox, together with the change
// they describe, and then appends them to the log. The outbox is only emptied by
// a later transaction, once its entries are known to be in the log, so a crash
// at any point neither loses nor repeats an entry. Every function here runs
// under the store's cross-process lock.
type auditFile struct{ path string }

func (s *FileStore) auditFile() auditFile {
	return auditFile{filepath.Join(filepath.Dir(s.path), "audit.jsonl")}
}

func (f auditFile) read() ([]AuditEntry, error) {
	content, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read audit log: %w", err)
	}
	entries := []AuditEntry{}
	for len(content) > 0 {
		line, rest, complete := bytes.Cut(content, []byte("\n"))
		if !complete {
			break // an interrupted append; the outbox still has the entry
		}
		content = rest
		var e AuditEntry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("invalid audit log entry %d: %w", len(entries)+1, err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func encodeAudit(entries []AuditEntry) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	for _, e := range entries {
		if err := encoder.Encode(e); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// flush appends the entries that the log does not have yet.
func (f auditFile) flush(entries []AuditEntry) (err error) {
	if len(entries) == 0 {
		return nil
	}
	data, err := encodeAudit(entries)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(f.path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return fmt.Errorf("open audit log: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	// Outbox entries are always the newest, so any already written are at the
	// end. Read a little more than their size to find where they start.
	start := max(0, size-int64(len(data))-1)
	tail := make([]byte, size-start)
	if _, err = file.ReadAt(tail, start); err != nil && err != io.EOF {
		return err
	}
	end := size
	if complete := bytes.LastIndexByte(tail, '\n') + 1; complete < len(tail) {
		end = start + int64(complete) // drop an interrupted append
		tail = tail[:complete]
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	for written := len(lines); written >= 0; written-- {
		if done := bytes.Join(lines[:written], nil); bytes.HasSuffix(tail, done) {
			data = data[len(done):]
			break
		}
	}
	if err = file.Truncate(end); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if _, err = file.WriteAt(data, end); err != nil {
		return err
	}
	return file.Sync()
}

func (f auditFile) replace(entries []AuditEntry) error {
	data, err := encodeAudit(entries)
	if err != nil {
		return err
	}
	return writeFileAtomically(f.path, data)
}

func (s *fileState) AppendAudit(e AuditEntry) { s.AuditOutbox = append(s.AuditOutbox, e) }

// auditEntries returns matches, newest first.
func (s *fileState) auditEntries(filter AuditFilter) ([]AuditEntry, error) {
	all, err := s.auditLog.read()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, e := range all[max(0, len(all)-len(s.AuditOutbox)):] {
		known[e.ID] = true
	}
	for _, e := range s.AuditOutbox {
		if !known[e.ID] {
			all = append(all, e)
		}
	}
	all = slices.DeleteFunc(all, func(e AuditEntry) bool { return !filter.matches(e) })
	slices.SortFunc(all, func(a, b AuditEntry) int { return bytes.Compare([]byte(b.ID), []byte(a.ID)) })
	return all, nil
}

func (s *fileState) CountAuditEntries(filter AuditFilter) (int, error) {
	entries, err := s.auditEntries(filter)
	return len(entries), err
}

func (s *fileState) CountAuditByHour(filter AuditFilter) (map[int]int, error) {
	entries, err := s.auditEntries(filter)
	counts := map[int]int{}
	for _, e := range entries {
		counts[int(e.At.Sub(filter.From)/time.Hour)]++
	}
	return counts, err
}

func (s *fileState) AuditEntries(filter AuditFilter, offset, limit int) ([]AuditEntry, error) {
	entries, err := s.auditEntries(filter)
	if err != nil {
		return nil, err
	}
	offset = min(offset, len(entries))
	return entries[offset:min(offset+limit, len(entries))], nil
}

// PruneAudit rewrites the log at once: deleting expired entries is safe even if
// the rest of the transaction fails.
func (s *fileState) PruneAudit(before time.Time) (int, error) {
	entries, err := s.auditLog.read()
	if err != nil {
		return 0, err
	}
	total := len(entries)
	entries = slices.DeleteFunc(entries, func(e AuditEntry) bool { return e.At.Before(before) })
	if len(entries) == total {
		return 0, nil
	}
	return total - len(entries), s.auditLog.replace(entries)
}
