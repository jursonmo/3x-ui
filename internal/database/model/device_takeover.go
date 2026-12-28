package model

type DeviceTakeover struct {
	ID        uint64 `json:"id" gorm:"primaryKey"`
	CreatedAt int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	Email     string `json:"email"`
	OldDevice string `json:"oldDevice"`
	NewDevice string `json:"newDevice"`
	OldIP     string `json:"oldIp"`
	NewIP     string `json:"newIp"`
	Closed    int    `json:"closed"`
}

// DeviceCredential binds one registered HWID to a VLESS credential for one account.
type DeviceCredential struct {
	ID         uint64 `gorm:"primaryKey"`
	Credential string `gorm:"not null;uniqueIndex;size:36"`
	OwnerUUID  string `gorm:"not null;uniqueIndex:idx_device_owner"`
	ClientID   int    `gorm:"uniqueIndex:idx_device_owner"`
	HwidID     int    `gorm:"uniqueIndex:idx_device_owner"`
}
