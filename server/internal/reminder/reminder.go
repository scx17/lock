package reminder

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/storage"
)

type Service struct{ Store *storage.Store }

type Message struct {
	ID          string `json:"id"`
	DeliveryID  string `json:"deliveryId"`
	DeviceID    string `json:"deviceId"`
	Content     string `json:"content"`
	SendAt      string `json:"sendAt"`
	ExpiresAt   string `json:"expiresAt"`
	State       string `json:"state"`
	DisplayedAt string `json:"displayedAt,omitempty"`
}

type Receipt struct {
	DeliveryID  string    `json:"deliveryId"`
	DisplayedAt time.Time `json:"displayedAt"`
}

func (s *Service) Create(ctx context.Context, content string, deviceIDs []string, sendAt, now time.Time) (string, error) {
	content = strings.TrimSpace(content)
	if content == "" || len(content) > 4000 || len(deviceIDs) == 0 || len(deviceIDs) > 100 {
		return "", errors.New("提醒需填写 1～4000 字节内容并选择设备")
	}
	if sendAt.IsZero() {
		sendAt = now
	}
	if sendAt.Before(now.Add(-time.Minute)) {
		return "", errors.New("计划发送时间不能早于当前时间")
	}
	deviceIDs = slices.Clone(deviceIDs)
	slices.Sort(deviceIDs)
	deviceIDs = slices.Compact(deviceIDs)
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id := uuid.NewString()
	_, err = tx.ExecContext(ctx, "INSERT INTO reminders(id,content,send_at,expires_at) VALUES(?,?,?,?)", id, content, sendAt.UTC().Format(time.RFC3339Nano), sendAt.Add(5*time.Minute).UTC().Format(time.RFC3339Nano))
	if err != nil {
		return "", err
	}
	for _, deviceID := range deviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO reminder_deliveries(id,reminder_id,device_id) VALUES(?,?,?)", uuid.NewString(), id, deviceID); err != nil {
			return "", errors.New("目标设备不存在，提醒未保存")
		}
	}
	return id, tx.Commit()
}

// Sync 区分投递与真实展示；重复下发由客户端按 deliveryId 持久化去重。
func Sync(ctx context.Context, tx *sql.Tx, deviceID string, receipts []Receipt, now time.Time) ([]Message, error) {
	for _, receipt := range receipts {
		var sendAt, expiresAt, deliveredAt, state string
		err := tx.QueryRowContext(ctx, `SELECT r.send_at,r.expires_at,d.delivered_at,d.state FROM reminder_deliveries d JOIN reminders r ON r.id=d.reminder_id WHERE d.id=? AND d.device_id=?`, receipt.DeliveryID, deviceID).Scan(&sendAt, &expiresAt, &deliveredAt, &state)
		if err != nil {
			return nil, errors.New("提醒回执不属于本设备")
		}
		if state == "displayed" {
			continue
		}
		start, _ := time.Parse(time.RFC3339Nano, sendAt)
		end, _ := time.Parse(time.RFC3339Nano, expiresAt)
		delivered, _ := time.Parse(time.RFC3339Nano, deliveredAt)
		if deliveredAt == "" || receipt.DisplayedAt.Before(start) || receipt.DisplayedAt.Before(delivered) || !receipt.DisplayedAt.Before(end) || receipt.DisplayedAt.After(now) {
			return nil, errors.New("提醒展示回执时间或状态无效")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE reminder_deliveries SET state='displayed',displayed_at=? WHERE id=?", receipt.DisplayedAt.UTC().Format(time.RFC3339Nano), receipt.DeliveryID); err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,d.id,d.device_id,r.content,r.send_at,r.expires_at,d.state,d.displayed_at FROM reminder_deliveries d JOIN reminders r ON r.id=d.reminder_id WHERE d.device_id=? AND d.state IN ('pending','delivered') ORDER BY r.send_at,d.id`, deviceID)
	if err != nil {
		return nil, err
	}
	items := []Message{}
	for rows.Next() {
		var item Message
		if err := rows.Scan(&item.ID, &item.DeliveryID, &item.DeviceID, &item.Content, &item.SendAt, &item.ExpiresAt, &item.State, &item.DisplayedAt); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := []Message{}
	for _, item := range items {
		start, _ := time.Parse(time.RFC3339Nano, item.SendAt)
		end, _ := time.Parse(time.RFC3339Nano, item.ExpiresAt)
		if !now.Before(end) {
			if _, err := tx.ExecContext(ctx, "UPDATE reminder_deliveries SET state='expired' WHERE id=?", item.DeliveryID); err != nil {
				return nil, err
			}
			continue
		}
		if now.Before(start) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE reminder_deliveries SET state='delivered',delivered_at=CASE WHEN delivered_at='' THEN ? ELSE delivered_at END WHERE id=?", now.UTC().Format(time.RFC3339Nano), item.DeliveryID); err != nil {
			return nil, err
		}
		item.State = "delivered"
		result = append(result, item)
	}
	return result, nil
}

func (s *Service) List(ctx context.Context, now time.Time) ([]Message, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `SELECT r.id,d.id,d.device_id,r.content,r.send_at,r.expires_at,d.state,d.displayed_at FROM reminder_deliveries d JOIN reminders r ON r.id=d.reminder_id ORDER BY r.send_at DESC,d.device_id LIMIT 300`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Message{}
	for rows.Next() {
		var item Message
		if err := rows.Scan(&item.ID, &item.DeliveryID, &item.DeviceID, &item.Content, &item.SendAt, &item.ExpiresAt, &item.State, &item.DisplayedAt); err != nil {
			return nil, err
		}
		end, _ := time.Parse(time.RFC3339Nano, item.ExpiresAt)
		if item.State != "displayed" && !now.Before(end) {
			item.State = "expired"
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
