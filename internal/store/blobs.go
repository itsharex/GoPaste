package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopaste/internal/types"
)

// ErrHistoryLimit 表示单条记录及其本地资源已超过自动历史容量上限
var ErrHistoryLimit = errors.New("store: record exceeds history storage limit")

// blobName 按原始字节生成资源文件名以复用相同内容
func blobName(data []byte, ext string) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:16]) + "." + strings.TrimPrefix(ext, ".")
}

// cloneRecord 复制记录和文件列表以隔离未提交的修改
func cloneRecord(r *types.Record) *types.Record {
	cp := *r
	cp.Files = slices.Clone(r.Files)
	return &cp
}

// recordHash 按旧格式逐字段写入指纹，保留空白、大小写和分隔符且不拼接整段正文
func recordHash(r *types.Record) string {
	if r.Kind == types.KindImage && r.Image != "" {
		return "image:" + r.Image
	}
	h := sha256.New()
	writeField := func(value string) {
		h.Write([]byte(value))
		h.Write([]byte{0})
	}
	writeField(string(r.Kind))
	switch r.Kind {
	case types.KindText, types.KindLink, types.KindColor:
		if r.Text == "" && r.HTML == "" {
			return ""
		}
		writeField(r.Text)
		writeField(r.HTML)
	case types.KindFile:
		if len(r.Files) == 0 || len(r.Files) == 1 && r.Files[0].Path == "" {
			return ""
		}
		for _, f := range r.Files {
			writeField(f.Path)
		}
	default:
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// recordBlobs 在固定长度的数组内去重，同一资源作为图标与原图时只计一次
func recordBlobs(r *types.Record) [3]string {
	names := [3]string{r.Image, r.PreviewImage, r.Source.Icon}
	if names[2] == names[0] || names[2] == names[1] {
		names[2] = ""
	}
	if names[1] == names[0] {
		names[1] = ""
	}
	return names
}

// references 汇总记录引用的独立原图、预览图与来源图标
func references(records []*types.Record) map[string]int64 {
	refs := make(map[string]int64)
	for _, r := range records {
		for _, name := range recordBlobs(r) {
			if name != "" {
				refs[name] = 0
			}
		}
	}
	return refs
}

// blobSizeLocked 按加密文件的落盘字节数计算本地资源容量
func (s *Store) blobSizeLocked(name string, pending map[string]int64) (int64, error) {
	if n, ok := pending[name]; ok {
		return n + 1 + int64(s.cipher.blob.Overhead()), nil
	}
	if n, ok := s.blobSizes[name]; ok {
		return n, nil
	}
	path := s.BlobPath(name)
	if path == "" {
		return 0, errors.New("store: bad blob name")
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	s.blobSizes[name] = info.Size()
	return info.Size(), nil
}

// protectedLocked 汇总普通列表永久保留的资源
func protectedLocked(records []*types.Record) map[string]int64 {
	protected := make(map[string]int64)
	for _, r := range records {
		if r.ListID != "" {
			for _, name := range recordBlobs(r) {
				if name != "" {
					protected[name] = 0
				}
			}
		}
	}
	return protected
}

// admitLocked 在落盘与清理前拒绝自身已超出历史容量的记录
func (s *Store) admitLocked(rec *types.Record, pending map[string]int64) error {
	if rec.ListID != "" {
		return nil
	}
	total := rec.DatabaseBytes
	var protected map[string]int64
	for _, name := range recordBlobs(rec) {
		if name == "" {
			continue
		}
		if protected == nil {
			protected = protectedLocked(s.records)
		}
		if _, ok := protected[name]; ok {
			continue
		}
		n, err := s.blobSizeLocked(name, pending)
		if err != nil {
			return err
		}
		total += n
	}
	if total > int64(s.settings.HistoryLimitMiB)<<20 {
		return ErrHistoryLimit
	}
	return nil
}

// pruneLocked 按条数、期限、数据库记录与去重资源容量保留最新历史并豁免普通列表
func (s *Store) pruneLocked(records []*types.Record) ([]*types.Record, error) {
	used := protectedLocked(records)
	kept := make([]*types.Record, 0, len(records))
	var total int64
	count := 0
	cutoff := time.Now().AddDate(0, 0, -s.settings.RetentionDays)
	for _, r := range records {
		if r.ListID != "" {
			kept = append(kept, r)
			continue
		}
		if count >= s.settings.MaxRecords || s.settings.RetentionDays > 0 && r.CreatedAt.Before(cutoff) {
			continue
		}
		refs := recordBlobs(r)
		extra := r.DatabaseBytes
		for _, name := range refs {
			if name == "" {
				continue
			}
			if _, ok := used[name]; ok {
				continue
			}
			n, err := s.blobSizeLocked(name, nil)
			if err != nil {
				return nil, err
			}
			extra += n
		}
		if total+extra > int64(s.settings.HistoryLimitMiB)<<20 {
			continue
		}
		total += extra
		count++
		kept = append(kept, r)
		for _, name := range refs {
			if name != "" {
				used[name] = 0
			}
		}
	}
	return kept, nil
}

// removeUnusedLocked 仅回收候选文件中已经没有记录引用的资源
func (s *Store) removeUnusedLocked(candidates map[string]int64) {
	if len(candidates) == 0 {
		return
	}
	used := references(s.records)
	for name := range candidates {
		if _, ok := used[name]; ok {
			continue
		}
		delete(s.blobSizes, name)
		if path := s.BlobPath(name); path != "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Print("removing unused blob: ", err)
			}
		}
	}
}

// saveBlobLocked 认证加密资源并原子写入文件
func (s *Store) saveBlobLocked(data []byte, name string) error {
	path := s.BlobPath(name)
	if path == "" {
		return errors.New("store: bad blob name")
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	delete(s.blobSizes, name)
	sealed := s.cipher.blob.Seal([]byte{blobVersion}, nil, data, []byte(name))
	return writeAtomic(path, sealed)
}

// writeAtomic 将完整文件同步到临时路径后原子替换目标
func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}

// migrateBlobs 验证旧资源的加密副本后移除旧历史文件
func (s *Store) migrateBlobs() error {
	old := filepath.Join(s.dir, "blobs")
	entries, err := os.ReadDir(old)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	refs := references(s.records)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if _, used := refs[name]; used {
			data, err := os.ReadFile(filepath.Join(old, name))
			if err != nil {
				return err
			}
			if err := s.saveBlobLocked(data, name); err != nil {
				return err
			}
			plain, err := s.ReadBlob(name)
			if err != nil {
				return err
			}
			if !slices.Equal(plain, data) {
				return errors.New("store: migrated resource differs from original")
			}
		}
	}
	for _, e := range entries {
		if !e.IsDir() {
			if err := os.Remove(filepath.Join(old, e.Name())); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{indexFile, legacySettingsFile, legacyDatabaseFile, legacyDatabaseFile + "-wal", legacyDatabaseFile + "-shm", legacyDatabaseFile + "-journal"} {
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
