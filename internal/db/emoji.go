package db

import (
	"context"
	"fmt"
	"time"

	"mochi-oa-server-go/internal/logger"
	"mochi-oa-server-go/internal/types"
)

// 本文件实现自定义表情（emoji_packets + emojis 表）的 MySQL 访问。
// 磁盘文件复制由 http handler 完成；仓储只负责记录入库/查询/删除。

// emojiToItem 把表情行记录转成对外 EmojiItem。
func emojiToItem(r types.EmojiRow) types.EmojiItem {
	return types.EmojiItem{
		ID:       r.ID,
		Key:      r.EmojiKey,
		Filename: r.Filename,
		URL:      r.URL,
		Mime:     r.Mime,
		Size:     r.Size,
	}
}

// ListEmojiPackets 返回当前用户的全部表情包，按包分组（包内表情按 id 升序）。
func (s *MySqlStore) ListEmojiPackets(ctx context.Context, userID int64) ([]types.EmojiPacket, error) {
	var packets []types.EmojiPacketRow
	err := s.gorm.WithContext(ctx).Table("emoji_packets").
		Where("user_id = ?", userID).
		Order("id ASC").
		Find(&packets).Error
	if err != nil {
		return nil, err
	}

	out := make([]types.EmojiPacket, 0, len(packets))
	for _, p := range packets {
		var rows []types.EmojiRow
		if err := s.gorm.WithContext(ctx).Table("emojis").
			Where("packet_id = ?", p.PacketID).
			Order("id ASC").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		emojis := make([]types.EmojiItem, 0, len(rows))
		for _, r := range rows {
			emojis = append(emojis, emojiToItem(r))
		}
		out = append(out, types.EmojiPacket{
			PacketID:   p.PacketID,
			PacketName: p.PacketName,
			Source:     p.Source,
			Emojis:     emojis,
		})
	}
	return out, nil
}

// FindPacketByChecksum 按用户 + zip 整包 checksum 查已安装包；未命中返回 nil。
func (s *MySqlStore) FindPacketByChecksum(ctx context.Context, userID int64, checksum string) (*types.EmojiPacketRow, error) {
	if checksum == "" {
		return nil, nil
	}
	var row types.EmojiPacketRow
	err := s.gorm.WithContext(ctx).Table("emoji_packets").
		Where("user_id = ? AND checksum = ?", userID, checksum).
		Order("id DESC").Limit(1).Take(&row).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CreatePacket 新建表情包记录，返回落库后的包（含自增 id）。
// PacketID 为空时按自增 id 生成 emoji_{id} 并回写。
func (s *MySqlStore) CreatePacket(ctx context.Context, in types.EmojiPacketRow) (*types.EmojiPacketRow, error) {
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC()
	}
	if err := s.gorm.WithContext(ctx).Table("emoji_packets").Create(&in).Error; err != nil {
		logger.Error("db/emoji", "表情包入库失败", "userID", in.UserID, "packet", in.PacketID, "error", err.Error())
		return nil, err
	}
	if in.PacketID == "" {
		in.PacketID = fmt.Sprintf("emoji_%d", in.ID)
		if err := s.gorm.WithContext(ctx).Table("emoji_packets").
			Where("id = ?", in.ID).Update("packet_id", in.PacketID).Error; err != nil {
			logger.Warn("db/emoji", "回写表情包 packet_id 失败", "id", in.ID, "error", err.Error())
		}
	}
	return &in, nil
}

// SetPacketCount 更新包内表情计数。
func (s *MySqlStore) SetPacketCount(ctx context.Context, packetID string, count int64) error {
	return s.gorm.WithContext(ctx).Table("emoji_packets").
		Where("packet_id = ?", packetID).
		Update("emoji_count", count).Error
}

// GetPacket 按 packet_id 取包记录。
func (s *MySqlStore) GetPacket(ctx context.Context, packetID string) (*types.EmojiPacketRow, error) {
	var row types.EmojiPacketRow
	err := s.gorm.WithContext(ctx).Table("emoji_packets").
		Where("packet_id = ?", packetID).Take(&row).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// emojiKeyTaken 判断同包内该 key 是否已被占用（排除指定行）。
func (s *MySqlStore) emojiKeyTaken(ctx context.Context, packetID, key string, excludeID int64) (bool, error) {
	var cnt int64
	q := s.gorm.WithContext(ctx).Table("emojis").
		Where("packet_id = ? AND emoji_key = ?", packetID, key)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	err := q.Count(&cnt).Error
	return cnt > 0, err
}

// uniqueEmojiKey 同包内 key 占用时依次追加 _1、_2… 后缀。
func (s *MySqlStore) uniqueEmojiKey(ctx context.Context, packetID, key string) string {
	base := key
	for n := 1; ; n++ {
		taken, err := s.emojiKeyTaken(ctx, packetID, base, 0)
		if err != nil {
			return key // 判重失败退回原 key，避免阻断入库
		}
		if !taken {
			return base
		}
		base = fmt.Sprintf("%s_%d", key, n)
	}
}

// FindEmojiByHash 按用户 + 包 + 内容 hash 查已有表情；未命中返回 nil, false。
func (s *MySqlStore) FindEmojiByHash(ctx context.Context, userID int64, packetID, hash string) (*types.EmojiItem, bool, error) {
	if hash == "" {
		return nil, false, nil
	}
	var row types.EmojiRow
	err := s.gorm.WithContext(ctx).Table("emojis").
		Where("user_id = ? AND packet_id = ? AND hash = ?", userID, packetID, hash).
		Order("id ASC").Limit(1).Take(&row).Error
	if gormNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	item := emojiToItem(row)
	return &item, true, nil
}

// UpsertEmoji 入库单条表情：同包按 hash 去重，命中返回已有；key 冲突追加后缀。
func (s *MySqlStore) UpsertEmoji(ctx context.Context, userID int64, packetID, packetName, source string, in types.EmojiInput) (*types.EmojiItem, error) {
	if in.Key == "" {
		in.Key = "emoji"
	}
	// 同包同 hash 视为同一内容，复用已有记录，不重复落库。
	if in.Hash != "" {
		var exist types.EmojiRow
		err := s.gorm.WithContext(ctx).Table("emojis").
			Where("user_id = ? AND packet_id = ? AND hash = ?", userID, packetID, in.Hash).
			Order("id ASC").Limit(1).Take(&exist).Error
		if err == nil {
			item := emojiToItem(exist)
			return &item, nil
		}
	}

	key := s.uniqueEmojiKey(ctx, packetID, in.Key)
	row := types.EmojiRow{
		UserID:     userID,
		PacketID:   packetID,
		PacketName: packetName,
		EmojiKey:   key,
		Filename:   in.Filename,
		URL:        in.URL,
		Mime:       in.Mime,
		Size:       in.Size,
		Hash:       in.Hash,
		Source:     source,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.gorm.WithContext(ctx).Table("emojis").Create(&row).Error; err != nil {
		logger.Error("db/emoji", "表情入库失败", "userID", userID, "packet", packetID, "key", key, "error", err.Error())
		return nil, err
	}
	item := emojiToItem(row)
	return &item, nil
}

// CountEmojis 统计某包内表情条数。
func (s *MySqlStore) CountEmojis(ctx context.Context, packetID string) (int64, error) {
	var cnt int64
	err := s.gorm.WithContext(ctx).Table("emojis").
		Where("packet_id = ?", packetID).
		Count(&cnt).Error
	return cnt, err
}

// DeleteEmoji 删除单条表情（仅本人），返回是否命中。
func (s *MySqlStore) DeleteEmoji(ctx context.Context, userID int64, emojiID int64) (bool, error) {
	res := s.gorm.WithContext(ctx).Table("emojis").
		Where("id = ? AND user_id = ?", emojiID, userID).
		Delete(&types.EmojiRow{})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// DeleteEmojiPackage 删除整包及其表情（仅本人），返回删除表情条数。
func (s *MySqlStore) DeleteEmojiPackage(ctx context.Context, userID int64, packetID string) (int64, error) {
	del := s.gorm.WithContext(ctx).Table("emojis").
		Where("user_id = ? AND packet_id = ?", userID, packetID).
		Delete(&types.EmojiRow{})
	if del.Error != nil {
		return 0, del.Error
	}
	// 包记录一并删除（失败不阻断表情删除结果）。
	if err := s.gorm.WithContext(ctx).Table("emoji_packets").
		Where("user_id = ? AND packet_id = ?", userID, packetID).
		Delete(&types.EmojiPacketRow{}).Error; err != nil {
		logger.Warn("db/emoji", "删除表情包记录失败", "packet", packetID, "error", err.Error())
	}
	return del.RowsAffected, nil
}
