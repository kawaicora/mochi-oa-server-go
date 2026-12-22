package http

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"mochi-oa-server-go/internal/config"
	"mochi-oa-server-go/internal/db"
	"mochi-oa-server-go/internal/logger"
	"mochi-oa-server-go/internal/types"
)

// 自定义表情 REST：单张收藏、表情包列表、zip 表情包安装、删除。
// 磁盘文件落在 <File.Dir>/emoji/<PacketID>/<Filename>，复用 /files/ 静态下载。

type emojiHandler struct {
	store db.Store
	cfg   *config.ServerConfig
}

// RegisterEmojiRoutes 注册表情相关 HTTP 路由。
func RegisterEmojiRoutes(mux *http.ServeMux, store db.Store, cfg *config.ServerConfig) {
	h := &emojiHandler{store: store, cfg: cfg}
	mux.HandleFunc("GET /api/emoji/list", h.list)
	mux.HandleFunc("POST /api/emoji/favorite", h.favorite)
	mux.HandleFunc("POST /api/emoji/package", h.installPackage)
	mux.HandleFunc("DELETE /api/emoji/{id}", h.deleteEmoji)
	mux.HandleFunc("DELETE /api/emoji/package/{packetId}", h.deletePackage)
}

// 表情图片扩展名白名单。
var emojiImageExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".bmp": true, ".webp": true, ".svg": true,
}

// manifest 清单文件名（任意一个命中即按清单解析）。
var emojiManifestNames = map[string]bool{
	"manifest.json": true, "emojis.json": true, "package.json": true,
	"emoji.txt": true, "manifest.txt": true,
}

// emojiRootDir 表情磁盘根目录绝对路径。
func (h *emojiHandler) emojiRootDir() (string, error) {
	root, err := filepath.Abs(h.cfg.File.Dir)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "emoji")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// emojiURL 生成表情对外 URL（相对 /files/emoji/...）。
func emojiURL(packetID, diskName string) string {
	return "/files/emoji/" + packetID + "/" + strings.ReplaceAll(urlQueryEscape(diskName), "%2F", "/")
}

// ─── 收藏 ────────────────────────────────────────────────────────

// favoritePacketID 收藏包固定包 id。
func favoritePacketID(uid int64) string {
	return fmt.Sprintf("emoji_%d", uid)
}

// resolveEntityRecord 按 fileId 或 url 解析到实体文件记录（引用记录沿 using_file_id 跳转）。
func (h *emojiHandler) resolveEntityRecord(ctx context.Context, fileID, rawURL string) (*types.FileRecord, error) {
	var rec *types.FileRecord
	if fileID != "" {
		r, err := h.store.GetFileByUUID(ctx, fileID)
		if err != nil {
			return nil, err
		}
		rec = r
	} else if rawURL != "" {
		// 去掉可能的 origin，取 /files/ 路径段。
		p := rawURL
		if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
			p = u.Path
		}
		decoded := strings.TrimPrefix(p, "/files/")
		if d, err := urlPathUnescape(decoded); err == nil {
			decoded = d
		}
		rec = h.lookupRecordByURL(ctx, decoded)
	}
	if rec == nil {
		return nil, nil
	}
	if rec.UsingFileID != "" {
		ent, err := h.store.GetFileByUUID(ctx, rec.UsingFileID)
		if err != nil {
			return nil, err
		}
		if ent != nil {
			rec = ent
		}
	}
	return rec, nil
}

// lookupRecordByURL 按下载路径查文件记录（先转义后原始，与 files download 一致）。
func (h *emojiHandler) lookupRecordByURL(ctx context.Context, decoded string) *types.FileRecord {
	if h.store == nil {
		return nil
	}
	escaped := "/files/" + escapeBasenamePath(decoded)
	if rec, err := h.store.GetFileByURL(ctx, escaped); err == nil && rec != nil {
		return rec
	}
	if rec, err := h.store.GetFileByURL(ctx, "/files/"+decoded); err == nil && rec != nil {
		return rec
	}
	return nil
}

// ensureFavoritePacket 确保收藏包记录存在，返回包 id。
func (h *emojiHandler) ensureFavoritePacket(ctx context.Context, uid int64) (string, error) {
	packetID := favoritePacketID(uid)
	existing, err := h.store.GetPacket(ctx, packetID)
	if err != nil {
		return "", err
	}
	if existing != nil {
		return packetID, nil
	}
	_, err = h.store.CreatePacket(ctx, types.EmojiPacketRow{
		UserID:     uid,
		PacketID:   packetID,
		PacketName: "我的收藏",
		Source:     "favorite",
	})
	if err != nil {
		return "", err
	}
	return packetID, nil
}

// readEntityBytes 读取实体记录对应的磁盘字节。
func (h *emojiHandler) readEntityBytes(rec *types.FileRecord) ([]byte, error) {
	physRel := strings.TrimPrefix(rec.URL, "/files/")
	decoded, err := urlPathUnescape(physRel)
	if err != nil {
		return nil, err
	}
	full := safeDownloadPath(h.cfg, decoded)
	if full == "" {
		return nil, fmt.Errorf("文件路径越界")
	}
	return os.ReadFile(full)
}

// favorite 收藏一张聊天图片：复制独立副本到收藏包目录并入库。
func (h *emojiHandler) favorite(w http.ResponseWriter, r *http.Request) {
	setFileCORS(w)
	uid := authedUserId(r, h.store, h.cfg)
	if uid <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "未登录"})
		return
	}
	var body struct {
		URL    string `json:"url"`
		FileID string `json:"fileId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "参数不合法"})
		return
	}

	rec, err := h.resolveEntityRecord(r.Context(), body.FileID, body.URL)
	if err != nil {
		logger.Error("http/emoji", "解析来源图片失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}
	if rec == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "来源图片不存在"})
		return
	}
	buf, err := h.readEntityBytes(rec)
	if err != nil {
		logger.Error("http/emoji", "读取来源图片失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}

	sum := sha256.Sum256(buf)
	hash := hex.EncodeToString(sum[:])

	packetID, err := h.ensureFavoritePacket(r.Context(), uid)
	if err != nil {
		logger.Error("http/emoji", "收藏包建包失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}
	// 同包同内容 hash 已存在：直接复用，不重复写盘入库。
	if exist, hit, hashErr := h.store.FindEmojiByHash(r.Context(), uid, packetID, hash); hashErr != nil {
		logger.Error("http/emoji", "收藏表情查重失败", "packet", packetID, "error", hashErr.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	} else if hit {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicated": true, "emoji": exist, "packetId": packetID})
		return
	}
	root, err := h.emojiRootDir()
	if err != nil {
		logger.Error("http/emoji", "表情存储目录准备失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "存储目录失败"})
		return
	}
	dir := filepath.Join(root, packetID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logger.Error("http/emoji", "收藏包目录创建失败", "packet", packetID, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}
	origName := sanitizeName(rec.Filename)
	if origName == "" {
		origName = "emoji"
	}
	diskName := uniqueDiskName(dir, origName)
	if err := os.WriteFile(filepath.Join(dir, diskName), buf, 0o644); err != nil {
		logger.Error("http/emoji", "收藏图片落盘失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}

	in := types.EmojiInput{
		Key:      stemName(origName),
		Filename: diskName,
		URL:      emojiURL(packetID, diskName),
		Mime:     rec.Mime,
		Size:     int64(len(buf)),
		Hash:     hash,
	}
	item, err := h.store.UpsertEmoji(r.Context(), uid, packetID, "我的收藏", "favorite", in)
	if err != nil {
		logger.Error("http/emoji", "收藏表情入库失败", "packet", packetID, "key", in.Key, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "收藏失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "emoji": item, "packetId": packetID})
}

// list 返回当前用户的表情包分组。
func (h *emojiHandler) list(w http.ResponseWriter, r *http.Request) {
	setFileCORS(w)
	uid := authedUserId(r, h.store, h.cfg)
	if uid <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "未登录"})
		return
	}
	packets, err := h.store.ListEmojiPackets(r.Context(), uid)
	if err != nil {
		logger.Error("http/emoji", "查询表情包失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "查询失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packets": packets})
}

// ─── zip 表情包安装 ──────────────────────────────────────────────

// zipImageEntry 解压出的图片条目。
type zipImageEntry struct {
	rel  string
	base string
	ext  string
}

// manifestData 清单解析结果。
type manifestData struct {
	packetName string
	mapping    map[string]string // key -> 图片文件名（basename）
	hasManifest bool
}

// extractZip 解压 zip 到临时目录，收集图片条目并解析清单。返回临时目录（调用方负责清理）。
func extractZip(zipBuf []byte) (string, []zipImageEntry, manifestData, error) {
	reader, err := zip.NewReader(bytes.NewReader(zipBuf), int64(len(zipBuf)))
	if err != nil {
		return "", nil, manifestData{}, fmt.Errorf("zip 解析失败")
	}
	tmp, err := os.MkdirTemp("", "emoji-pkg-")
	if err != nil {
		return "", nil, manifestData{}, err
	}

	var images []zipImageEntry
	var manifestContent string
	manifestFound := false

	for _, f := range reader.File {
		clean := filepath.Clean(f.Name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || filepath.IsAbs(clean) {
			continue // 防穿越
		}
		base := filepath.Base(clean)
		ext := strings.ToLower(path.Ext(base))
		lowerBase := strings.ToLower(base)

		if emojiManifestNames[lowerBase] {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			content, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
			rc.Close()
			manifestContent = string(content)
			manifestFound = true
			continue
		}
		if !emojiImageExt[ext] {
			continue
		}
		dest := filepath.Join(tmp, clean)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			continue
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			continue
		}
		out.Close()
		rc.Close()
		images = append(images, zipImageEntry{rel: clean, base: base, ext: ext})
	}

	md := manifestData{hasManifest: manifestFound, mapping: map[string]string{}}
	if manifestFound {
		md.packetName, md.mapping = parseManifest(manifestContent)
	}
	return tmp, images, md, nil
}

// parseManifest 解析清单：JSON 对象/数组，或文本 key=>file / key: file。
func parseManifest(content string) (string, map[string]string) {
	mapping := map[string]string{}
	packetName := ""
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return packetName, mapping
	}

	var raw any
	if err := json.Unmarshal([]byte(trimmed), &raw); err == nil {
		switch v := raw.(type) {
		case map[string]any:
			if name, ok := v["name"].(string); ok && name != "" {
				packetName = name
			}
			// 优先取 emojis 子表；否则整个对象当 key→图片名。
			if emojis, ok := v["emojis"].(map[string]any); ok {
				for k, iv := range emojis {
					if s, ok := iv.(string); ok && s != "" {
						mapping[k] = s
					}
				}
			} else {
				for k, iv := range v {
					if s, ok := iv.(string); ok && s != "" {
						mapping[k] = s
					}
				}
			}
		case []any:
			for _, item := range v {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				key := firstString(m, "key", "name", "emoji")
				image := firstString(m, "image", "file", "src", "url")
				if key != "" && image != "" {
					mapping[key] = image
				}
			}
		}
		return packetName, mapping
	}

	// 文本清单：每行 key=>file 或 key: file。
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		sep := "=>"
		idx := strings.Index(line, sep)
		if idx < 0 {
			sep = ":"
			idx = strings.Index(line, sep)
		}
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		file := strings.TrimSpace(line[idx+len(sep):])
		if key != "" && file != "" {
			mapping[key] = file
		}
	}
	return packetName, mapping
}

// firstString 按候选键取字符串值。
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// installPackage 上传 zip 安装表情包：checksum 去重，命中跳过；未命中解压入库。
func (h *emojiHandler) installPackage(w http.ResponseWriter, r *http.Request) {
	setFileCORS(w)
	uid := authedUserId(r, h.store, h.cfg)
	if uid <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "未登录"})
		return
	}

	// 大小上限复用文件配置（表情包通常很小）。
	if err := r.ParseMultipartForm(h.cfg.File.MaxBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "上传失败: " + err.Error()})
		return
	}
	fh, fhHeader, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少 zip 文件字段 file"})
		return
	}
	defer fh.Close()
	zipBuf, err := io.ReadAll(io.LimitReader(fh, h.cfg.File.MaxBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "读取 zip 失败"})
		return
	}
	if len(zipBuf) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "zip 为空"})
		return
	}

	sum := sha256.Sum256(zipBuf)
	checksum := hex.EncodeToString(sum[:])

	// 1. 去重：同用户同 checksum 已安装 → 跳过，直接返回已有包。
	exist, dupErr := h.store.FindPacketByChecksum(r.Context(), uid, checksum)
	if dupErr != nil {
		logger.Error("http/emoji", "表情包去重查询失败", "error", dupErr.Error())
	} else if exist != nil {
		packets, listErr := h.store.ListEmojiPackets(r.Context(), uid)
		if listErr != nil {
			logger.Error("http/emoji", "表情包列表查询失败", "error", listErr.Error())
		}
		for _, p := range packets {
			if p.PacketID == exist.PacketID {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicated": true, "packet": p, "packetId": exist.PacketID})
				return
			}
		}
	}

	// 2. 解压临时目录并解析清单。
	tmp, images, md, err := extractZip(zipBuf)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	defer os.RemoveAll(tmp)

	if len(images) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "包内没有可用图片表情"})
		return
	}

	packetName := md.packetName
	if packetName == "" {
		packetName = strings.TrimSuffix(fhHeader.Filename, path.Ext(fhHeader.Filename))
		if packetName == "" {
			packetName = "表情包"
		}
	}

	// 3. 建包记录（packet_id 按自增 id 生成 emoji_{id}）。
	created, err := h.store.CreatePacket(r.Context(), types.EmojiPacketRow{
		UserID:     uid,
		PacketName: packetName,
		Source:     "package",
		Checksum:   checksum,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "建包失败"})
		return
	}
	packetID := created.PacketID

	root, err := h.emojiRootDir()
	if err != nil {
		logger.Error("http/emoji", "表情存储目录准备失败", "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "存储目录失败"})
		return
	}
	dir := filepath.Join(root, packetID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logger.Error("http/emoji", "表情包目录创建失败", "packet", packetID, "error", err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "存储目录失败"})
		return
	}

	// mapping 命中的图片 basename 集合；清单外平铺图片一并纳入（stem=key）。
	used := map[string]bool{}
	emojis := []types.EmojiItem{}

	// 先按清单映射入库。
	for key, imgBase := range md.mapping {
		entry := findImageEntry(images, imgBase)
		if entry == nil {
			continue
		}
		item, skip, err := h.copyPackageImage(r.Context(), uid, packetID, packetName, key, dir, tmp, entry)
		if err != nil {
			logger.Warn("http/emoji", "包内图片复制/入库失败，跳过", "packet", packetID, "key", key, "file", entry.base, "error", err.Error())
			continue
		}
		if !skip {
			emojis = append(emojis, *item)
		}
		used[entry.base] = true
	}
	// 清单外平铺图片。
	for _, entry := range images {
		if used[entry.base] {
			continue
		}
		key := stemName(entry.base)
		item, skip, err := h.copyPackageImage(r.Context(), uid, packetID, packetName, key, dir, tmp, &entry)
		if err != nil {
			logger.Warn("http/emoji", "包内图片复制/入库失败，跳过", "packet", packetID, "key", key, "file", entry.base, "error", err.Error())
			continue
		}
		if !skip {
			emojis = append(emojis, *item)
		}
	}

	if cntErr := h.store.SetPacketCount(r.Context(), packetID, int64(len(emojis))); cntErr != nil {
		logger.Warn("http/emoji", "包表情计数更新失败", "packet", packetID, "error", cntErr.Error())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"duplicated": false,
		"packet":    types.EmojiPacket{PacketID: packetID, PacketName: packetName, Source: "package", Emojis: emojis},
		"packetId":   packetID,
	})
}

// findImageEntry 按 basename 匹配图片条目。
func findImageEntry(images []zipImageEntry, base string) *zipImageEntry {
	for i := range images {
		if strings.EqualFold(images[i].base, base) {
			return &images[i]
		}
	}
	return nil
}

// copyPackageImage 复制单张包内图片到包目录并入库；skip=true 表示同包已存在同内容（未新增）。
func (h *emojiHandler) copyPackageImage(ctx context.Context, uid int64, packetID, packetName, key, dir, tmpDir string, entry *zipImageEntry) (*types.EmojiItem, bool, error) {
	src := filepath.Join(tmpDir, entry.rel)
	buf, err := os.ReadFile(src)
	if err != nil {
		return nil, false, err
	}
	sum := sha256.Sum256(buf)
	hash := hex.EncodeToString(sum[:])

	origName := sanitizeName(entry.base)
	if origName == "" {
		origName = "emoji" + entry.ext
	}
	diskName := uniqueDiskName(dir, origName)
	if err := os.WriteFile(filepath.Join(dir, diskName), buf, 0o644); err != nil {
		return nil, false, err
	}
	in := types.EmojiInput{
		Key:      stemName(origName),
		Filename: diskName,
		URL:      emojiURL(packetID, diskName),
		Mime:     mimeOf(origName),
		Size:     int64(len(buf)),
		Hash:     hash,
	}
	if key != "" {
		in.Key = key
	}
	item, err := h.store.UpsertEmoji(ctx, uid, packetID, packetName, "package", in)
	if err != nil {
		return nil, false, err
	}
	return item, false, nil
}

// ─── 删除 ───────────────────────────────────────────────────────

// deleteEmoji 删除单条表情（仅本人）。
func (h *emojiHandler) deleteEmoji(w http.ResponseWriter, r *http.Request) {
	setFileCORS(w)
	uid := authedUserId(r, h.store, h.cfg)
	if uid <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "未登录"})
		return
	}
	idStr := r.PathValue("id")
	emojiID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || emojiID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "参数不合法"})
		return
	}
	ok, err := h.store.DeleteEmoji(r.Context(), uid, emojiID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "删除失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
}

// deletePackage 卸载整包（仅本人）。
func (h *emojiHandler) deletePackage(w http.ResponseWriter, r *http.Request) {
	setFileCORS(w)
	uid := authedUserId(r, h.store, h.cfg)
	if uid <= 0 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "未登录"})
		return
	}
	packetID := r.PathValue("packetId")
	if packetID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "参数不合法"})
		return
	}
	n, err := h.store.DeleteEmojiPackage(r.Context(), uid, packetID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "删除失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": n})
}

// stemName 取文件名主干（去扩展名）作为默认 key。
func stemName(name string) string {
	stem := strings.TrimSuffix(name, path.Ext(name))
	if stem == "" {
		return "emoji"
	}
	return stem
}
