// Package store 使用 SQLCipher 保存历史与设置并加密资源文件
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gopaste/internal/types"
)

const (
	// indexFile 标识待迁移的旧版历史文件
	indexFile = "records.json"
	// schemaVersion 标识已完成旧版资源迁移的数据库版本
	schemaVersion = 3
	// encryptedBlobs 标识加密资源目录
	encryptedBlobs = "blobs.enc"
	// databaseFile 标识历史与设置共用的数据库
	databaseFile = "history.enc.db"
	// legacyDatabaseFile 标识待加密的明文历史数据库
	legacyDatabaseFile = "history.db"
	// legacySettingsFile 标识待迁移的旧版设置文件
	legacySettingsFile = "settings.json"
)

// Store 串行管理历史索引、资源文件与偏好设置
type Store struct {
	mu      sync.Mutex
	dir     string
	blobDir string
	// blobSizes 只缓存按内容寻址的密文长度，移除引用时同步淘汰
	blobSizes map[string]int64
	// records 仅缓存清理和去重需要的元数据，不保留正文与文件列表
	records []*types.Record
	db      *sql.DB
	// reader 只在查询时打开一个只读连接，避免搜索阻塞写入
	reader *sql.DB
	// revision 标记已经提交的历史变更，用于丢弃过期的查询结果
	revision  atomic.Uint64
	cipher    vaultCipher
	positions map[string]int64
	byID      map[string]*types.Record
	settings  types.Settings

	closed bool
}

// index 保存历史文件版本与有序记录
type index struct {
	Version int             `json:"version"`
	Records []*types.Record `json:"records"`
}

// OpenWithKey 使用指定的仓库主密钥解锁并迁移历史与资源
func OpenWithKey(dir string, key []byte) (*Store, error) {
	v, err := newVaultCipher(key)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, blobDir: filepath.Join(dir, encryptedBlobs), cipher: v, byID: map[string]*types.Record{}, blobSizes: make(map[string]int64)}
	if err := os.MkdirAll(s.blobDir, 0o700); err != nil {
		return nil, err
	}
	if err := migrateDatabase(dir, v.database); err != nil {
		return nil, err
	}
	s.settings = types.DefaultSettings()
	version, err := s.openDatabase()
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			s.db.Close()
		}
	}()
	if version < schemaVersion {
		if err := s.migrateBlobs(); err != nil {
			return nil, err
		}
		if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion)); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(filepath.Join(dir, legacyDatabaseFile)); err == nil {
		return nil, errors.New("检测到另一个版本写入的旧历史，请先备份两个数据库")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	kept, err := s.pruneLocked(s.records)
	if err != nil {
		return nil, err
	}
	if err := s.commitLocked(kept, nil); err != nil {
		return nil, err
	}
	// 清理启动前遗留的无引用文件，此时还没有采集或预览任务
	s.CollectGarbage()

	s.reader = databasePool(filepath.Join(s.dir, databaseFile), s.cipher.database, "mode=ro&_query_only=on")
	s.reader.SetConnMaxIdleTime(30 * time.Second)
	success = true
	return s, nil
}

// Dir 返回存储目录
func (s *Store) Dir() string { return s.dir }

// BlobDir 返回资源文件目录
func (s *Store) BlobDir() string { return s.blobDir }

// Settings 返回当前设置、排除应用及列表规则的副本
func (s *Store) Settings() types.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.settings
	cp.ExcludedApps = slices.Clone(s.settings.ExcludedApps)
	cp.CustomTabs = slices.Clone(s.settings.CustomTabs)
	for i := range cp.CustomTabs {
		cp.CustomTabs[i].Rules = slices.Clone(cp.CustomTabs[i].Rules)
	}
	return cp
}

// normalizeSettings 补齐基本偏好、初始化默认排除应用并迁移粘贴格式快捷键
func normalizeSettings(st *types.Settings) {
	if acc, ok := st.Shortcuts["pastePlain"]; ok {
		st.Shortcuts = maps.Clone(st.Shortcuts)
		if st.Shortcuts["pasteAs"] == "" {
			st.Shortcuts["pasteAs"] = acc
		}
		delete(st.Shortcuts, "pastePlain")
	}
	defaults := types.DefaultSettings()
	if st.MaxRecords <= 0 {
		st.MaxRecords = defaults.MaxRecords
	}
	if st.HistoryLimitMiB <= 0 {
		st.HistoryLimitMiB = defaults.HistoryLimitMiB
	}
	if strings.TrimSpace(st.Hotkey) == "" {
		st.Hotkey = defaults.Hotkey
	}
	if !st.ExcludedAppsInitialized {
		for _, app := range defaults.ExcludedApps {
			if !slices.ContainsFunc(st.ExcludedApps, func(existing types.ExcludedApp) bool { return strings.EqualFold(existing.ID, app.ID) }) {
				st.ExcludedApps = append(st.ExcludedApps, app)
			}
		}
		st.ExcludedAppsInitialized = true
	}
}

// SetSettings 在同一事务中保存设置与历史清理结果，失败时保留原设置
func (s *Store) SetSettings(st types.Settings) error {
	normalizeSettings(&st)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fs.ErrClosed
	}
	statement, err := settingsStatement(st)
	if err != nil {
		return err
	}
	prev := s.settings
	if st.MaxRecords == prev.MaxRecords && st.RetentionDays == prev.RetentionDays && st.HistoryLimitMiB == prev.HistoryLimitMiB {
		if _, err := s.db.Exec(statement.SQL, statement.Args...); err != nil {
			return err
		}
		s.settings = st
		return nil
	}
	s.settings = st
	kept, err := s.pruneLocked(s.records)
	if err == nil {
		err = s.commitLocked(kept, nil, statement)
	}
	if err != nil {
		s.settings = prev
	}
	return err
}

// DeleteTab 在同一事务中移除列表并解除归属，按最终状态统一裁剪失去保护的记录
func (s *Store) DeleteTab(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fs.ErrClosed
	}
	settings := s.settings
	i := slices.IndexFunc(settings.CustomTabs, func(tab types.Tab) bool { return tab.ID == id })
	if id == "" || id == "all" || i < 0 {
		return nil
	}
	settings.CustomTabs = slices.Delete(slices.Clone(settings.CustomTabs), i, i+1)
	save, err := settingsStatement(settings)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 在库内移除三个 JSON 字段，只把新的容量计量读回内存，避免批量加载正文
	rows, err := tx.Query(`UPDATE records SET list_id='',meta=json_remove(meta,'$.listId'),
 summary=json_remove(summary,'$.listId'),payload=json_remove(payload,'$.listId')
 WHERE list_id=? RETURNING id, `+recordBytesSQL, id, positionBytes)
	if err != nil {
		return err
	}
	defer rows.Close()
	sizes := make(map[string]int64)
	for rows.Next() {
		var recordID string
		var size int64
		if err := rows.Scan(&recordID, &size); err != nil {
			return err
		}
		sizes[recordID] = size
	}
	if err := rows.Err(); err != nil {
		return err
	}
	next := slices.Clone(s.records)
	for i, r := range next {
		if r.ListID != id {
			continue
		}
		size, ok := sizes[r.ID]
		if !ok {
			return errors.New("store: missing list member")
		}
		copy := *r
		copy.ListID, copy.DatabaseBytes = "", size
		next[i] = &copy
	}
	if len(sizes) > 0 {
		next, err = s.pruneLocked(next)
		if err != nil {
			return err
		}
	}
	if err := s.commitTxLocked(tx, next, nil, save); err != nil {
		return err
	}
	s.settings = settings
	return nil
}

// Count 从内存索引读取全部历史记录数
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

// List 按顺序读取完整历史快照
func (s *Store) List() []*types.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.readRecordsLocked("payload", "ORDER BY position DESC")
	if err != nil {
		log.Print("listing records: ", err)
	}
	return rows
}

// Get 按标识从数据库读取完整记录
func (s *Store) Get(id string) (*types.Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.getLocked(id)
	if err != nil {
		log.Print("reading record: ", err)
	}
	return r, r != nil && err == nil
}

// getLocked 在存储锁内读取完整内容
func (s *Store) getLocked(id string) (*types.Record, error) {
	if s.closed {
		return nil, fs.ErrClosed
	}
	rows, err := s.readRecordsLocked("payload", "WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// Add 保存已准备好资源的记录并报告是否合并重复内容
func (s *Store) Add(r *types.Record) (*types.Record, bool) {
	rec, merged, err := s.Capture(r, nil, nil)
	if err != nil {
		log.Print("saving record: ", err)
	}
	return rec, merged
}

// Capture 在锁外计算内容指纹，再串行去重、写入资源并提交容量裁剪结果
func (s *Store) Capture(r *types.Record, imageData, iconData []byte) (*types.Record, bool, error) {
	rec := cloneRecord(r)
	if len(imageData) > 0 {
		rec.Image = blobName(imageData, "png")
	}
	if len(iconData) > 0 {
		rec.Source.Icon = blobName(iconData, "png")
	}
	if rec.Hash == "" {
		rec.Hash = recordHash(rec)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false, fs.ErrClosed
	}
	if rec.ID == "" {
		rec.ID = NewID()
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now()
	}
	merged := false
	next := make([]*types.Record, 1, len(s.records)+1)
	for _, old := range s.records {
		if !merged && (rec.Hash != "" && rec.Hash == old.Hash || rec.Kind == types.KindImage && rec.Image != "" && rec.Image == old.Image) {
			merged = true
			old, err := s.getLocked(old.ID)
			if err != nil {
				return nil, false, err
			}
			rec.ID, rec.ListID = old.ID, old.ListID
			if rec.Title == "" {
				rec.Title = old.Title
			}
			if rec.PreviewImage == "" {
				rec.PreviewImage = old.PreviewImage
			}
			if rec.PreviewState == "" {
				rec.PreviewState = old.PreviewState
			}
			continue
		}
		next = append(next, old)
	}
	pending := map[string]int64{}
	if len(imageData) > 0 {
		pending[rec.Image] = int64(len(imageData))
	}
	if len(iconData) > 0 {
		pending[rec.Source.Icon] = int64(len(iconData))
	}
	row, err := encodeRecord(rec)
	if err != nil {
		return nil, false, err
	}
	if err := s.admitLocked(row.record, pending); err != nil {
		return nil, false, err
	}
	for _, blob := range []struct {
		data []byte
		name string
	}{{imageData, rec.Image}, {iconData, rec.Source.Icon}} {
		if len(blob.data) > 0 {
			if err := s.saveBlobLocked(blob.data, blob.name); err != nil {
				s.removeUnusedLocked(pending)
				return nil, false, err
			}
		}
	}
	next[0] = row.record
	kept, err := s.pruneLocked(next)
	if err == nil {
		err = s.commitLocked(kept, &row)
	}
	if err != nil {
		s.removeUnusedLocked(pending)
		return nil, false, err
	}
	return rec, merged, nil
}

// MoveToFront 将已有记录移至最前并持久化记录顺序
func (s *Store) MoveToFront(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fs.ErrClosed
	}
	i := slices.IndexFunc(s.records, func(r *types.Record) bool { return r.ID == id })
	if i <= 0 {
		return nil
	}
	next := slices.Clone(s.records)
	copy(next[1:i+1], next[:i])
	next[0] = s.records[i]
	return s.commitLocked(next, nil)
}

// Update 复制并修改指定记录，保存成功后再回收失去引用的文件
func (s *Store) Update(id string, fn func(*types.Record)) (*types.Record, bool) {
	r, ok, err := s.UpdatePreview(id, nil, "", fn)
	if err != nil {
		log.Print("updating record: ", err)
	}
	return r, ok
}

// UpdatePreview 原子提交记录修改与预览图片，拒绝已删除或关闭后的提交
func (s *Store) UpdatePreview(id string, data []byte, ext string, fn func(*types.Record)) (*types.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updatePreviewLocked(id, "", data, ext, fn)
}

// CanFetchPreview 在开始网络请求前检查链接是否仍需要预览
func (s *Store) CanFetchPreview(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingPreviewLocked(id)
}

// pendingPreviewLocked 使用常驻元数据检查开关、记录类型和完成状态
func (s *Store) pendingPreviewLocked(id string) bool {
	r := s.byID[id]
	return !s.closed && s.settings.LinkPreview && r != nil && r.Kind == types.KindLink && r.PreviewState == ""
}

// CompleteLinkPreview 在同一把写锁下检查任务、设置和链接地址，拒绝已取消或地址已变的预览
func (s *Store) CompleteLinkPreview(ctx context.Context, id, url string, data []byte, ext string, fn func(*types.Record)) (*types.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || !s.pendingPreviewLocked(id) {
		return nil, false, nil
	}
	return s.updatePreviewLocked(id, url, data, ext, fn)
}

// updatePreviewLocked 提交记录修改、去重指纹和预览资源，指定请求地址时先核对原记录
func (s *Store) updatePreviewLocked(id, url string, data []byte, ext string, fn func(*types.Record)) (*types.Record, bool, error) {
	if s.closed {
		return nil, false, fs.ErrClosed
	}
	old, err := s.getLocked(id)
	if err != nil {
		return nil, false, err
	}
	if old == nil || url != "" && old.URL != url {
		return nil, false, nil
	}
	rec := cloneRecord(old)
	fn(rec)
	edited := rec.Text != old.Text || rec.HTML != old.HTML
	if edited {
		rec.Hash = recordHash(rec)
	}
	pending := map[string]int64{}
	if len(data) > 0 {
		rec.PreviewImage = blobName(data, ext)
		pending[rec.PreviewImage] = int64(len(data))
	}
	row, err := encodeRecord(rec)
	if err != nil {
		return nil, false, err
	}
	if old.ListID == "" || len(data) > 0 {
		if err := s.admitLocked(row.record, pending); err != nil {
			return nil, false, err
		}
	}
	if len(data) > 0 {
		if err := s.saveBlobLocked(data, rec.PreviewImage); err != nil {
			return nil, false, err
		}
	}
	next := slices.Clone(s.records)
	for i, r := range next {
		if r.ID == id {
			next[i] = row.record
			break
		}
	}
	kept, err := s.pruneLocked(next)
	// 容量不足时保留原文，避免保存编辑的同时裁掉这条历史
	if err == nil && edited && !slices.Contains(kept, row.record) {
		err = ErrHistoryLimit
	}
	if err == nil {
		err = s.commitLocked(kept, &row)
	}
	if err != nil {
		s.removeUnusedLocked(pending)
		return nil, false, err
	}
	return rec, true, nil
}

// Delete 保存记录删除结果后回收不再使用的文件
func (s *Store) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.byID[id] == nil {
		return false
	}
	next := slices.DeleteFunc(slices.Clone(s.records), func(r *types.Record) bool { return r.ID == id })
	if err := s.commitLocked(next, nil); err != nil {
		log.Print("deleting record: ", err)
		return false
	}
	return true
}

// Clear 保存清空结果后回收全部已失去引用的文件
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fs.ErrClosed
	}
	return s.commitLocked(nil, nil)
}

// SaveBlob 原子写入独立资源并返回内容寻址的文件名
func (s *Store) SaveBlob(data []byte, ext string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", fs.ErrClosed
	}
	name := blobName(data, ext)
	return name, s.saveBlobLocked(data, name)
}

// BlobPath 返回加密资源的存储路径
func (s *Store) BlobPath(name string) string {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return ""
	}
	return filepath.Join(s.blobDir, s.cipher.diskName(name))
}

// ReadBlob 校验并解密资源原始字节
func (s *Store) ReadBlob(name string) ([]byte, error) {
	p := s.BlobPath(name)
	if p == "" {
		return nil, errors.New("store: bad blob name")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || data[0] != blobVersion {
		return nil, errors.New("store: invalid encrypted resource format")
	}
	return s.cipher.blob.Open(nil, nil, data[1:], []byte(name))
}

// CollectGarbage 在存储锁内清理无记录引用的资源与写入临时文件
func (s *Store) CollectGarbage() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0
	}
	used := make(map[string]bool)
	for name := range references(s.records) {
		used[s.cipher.diskName(name)] = true
	}

	entries, err := os.ReadDir(s.blobDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		_, referenced := used[e.Name()]
		if e.IsDir() || referenced {
			continue
		}
		if err := os.Remove(filepath.Join(s.blobDir, e.Name())); err == nil {
			n++
		}
	}
	return n
}

// Close 关闭数据库并拒绝后续资源提交
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return errors.Join(s.reader.Close(), s.db.Close())
}

// NewID 生成记录的随机标识
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(b[:])
}
