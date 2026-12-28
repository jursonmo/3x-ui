package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/deviceseat"
)

func (s *ClientService) DeviceTakeovers(ctx context.Context) ([]model.DeviceTakeover, error) {
	rows := make([]model.DeviceTakeover, 0)
	err := database.GetDB().WithContext(ctx).Order("id DESC").Limit(200).Find(&rows).Error
	return rows, err
}

func SubscriptionDeviceCredential(ctx context.Context, subID, email, hwid string) (string, error) {
	if len(hwid) < minHwidLength {
		return "", errors.New("device identifier required")
	}
	db := database.GetDB().WithContext(ctx)
	var owner struct {
		ClientID, HwidID int
		OwnerUUID        string
	}
	err := db.Table("clients AS c").Select("c.id AS client_id, h.id AS hwid_id, c.uuid AS owner_uuid").
		Joins("JOIN client_hwids h ON h.sub_id = c.sub_id").
		Where("c.email = ? AND c.sub_id = ? AND c.single_device_online = ? AND h.blocked = ? AND h.hwid_hash = ?", email, subID, true, false, hashHwid(hwid)).Take(&owner).Error
	if err != nil {
		return "", err
	}
	row := model.DeviceCredential{Credential: uuid.NewString(), OwnerUUID: owner.OwnerUUID, ClientID: owner.ClientID, HwidID: owner.HwidID}
	err = db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "client_id"}, {Name: "hwid_id"}, {Name: "owner_uuid"}}, DoNothing: true}).Create(&row).Error
	if err != nil {
		return "", err
	}
	var stored model.DeviceCredential
	err = db.Where("client_id = ? AND hwid_id = ? AND owner_uuid = ?", owner.ClientID, owner.HwidID, owner.OwnerUUID).Take(&stored).Error
	return stored.Credential, err
}

type DeviceSeatStore struct{}

func (DeviceSeatStore) Devices(ctx context.Context) ([]deviceseat.Credential, error) {
	var rows []deviceseat.Credential
	err := database.GetDB().WithContext(ctx).Table("device_credentials d").
		Select("d.credential, c.email AS account, h.hwid_hash AS device, d.client_id, d.hwid_id").
		Joins("JOIN clients c ON c.id = d.client_id AND c.uuid = d.owner_uuid JOIN client_hwids h ON h.id = d.hwid_id AND h.sub_id = c.sub_id").
		Where("c.single_device_online = ? AND c.enable = ? AND h.blocked = ?", true, true, false).Scan(&rows).Error
	return rows, err
}
func (DeviceSeatStore) Record(ctx context.Context, email string, e deviceseat.Takeover) error {
	return database.GetDB().WithContext(ctx).Create(&model.DeviceTakeover{Email: email, OldDevice: shortHwidFingerprint(e.Old.Device), NewDevice: shortHwidFingerprint(e.New.Device), OldIP: e.Old.IP.String(), NewIP: e.New.IP.String(), Closed: e.Closed}).Error
}

func validateDeviceInbounds(db *gorm.DB, ids []int) error {
	var count int64
	if err := db.Model(&model.Inbound{}).Where("id IN ? AND protocol = ? AND node_id IS NULL", ids, model.VLESS).Count(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return errors.New("single device online requires local VLESS inbounds")
	}
	return nil
}
