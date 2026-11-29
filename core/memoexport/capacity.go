package memoexport

import (
	"encoding/json"
	"errors"
)

// ErrCapacity means that the selection cannot be guaranteed to fit an importable archive.
var ErrCapacity = errors.New("select fewer notes for this ZIP or back up the entire data volume")

// Capacity checks the reader's limits before a download starts. It budgets
// uncompressed text plus Deflate block overhead, both copies of each ZIP name,
// local and central headers, timestamps, data descriptors and ZIP64 records.
type Capacity struct {
	bytes   int64
	entries int
}

func (c *Capacity) add(name string, size int64, deflate bool) error {
	if size < 0 || size > MaxArchiveBytes {
		return ErrCapacity
	}
	if deflate {
		size += size/128 + 64
	}
	c.bytes += size + 256 + 2*int64(len(name))
	c.entries++
	if c.entries > maxEntries || c.bytes+128 > MaxArchiveBytes {
		return ErrCapacity
	}
	return nil
}

func (c *Capacity) AddManifest(manifest *Manifest) error {
	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	// The writer fills in the two format fields and appends a newline.
	size := int64(len(data) + len(Format) + len(FormatVersion) + 1)
	if size > maxManifestBytes {
		return ErrCapacity
	}
	return c.add(ManifestEntry, size, true)
}

func (c *Capacity) AddMemo(memo *Memo, contentBytes int64) error {
	if contentBytes > maxContentBytes {
		return ErrCapacity
	}
	data, err := json.Marshal(memo)
	if err != nil {
		return err
	}
	size := int64(len(data) + 1)
	if size > maxRecordBytes {
		return ErrCapacity
	}
	if err := c.add(RecordPath(memo.UID), size, true); err != nil {
		return err
	}
	if err := c.add(memo.ContentPath, contentBytes, true); err != nil {
		return err
	}
	for _, file := range memo.Attachments {
		if file.Path != "" {
			if err := c.add(file.Path, file.Size, false); err != nil {
				return err
			}
		}
	}
	return nil
}
