package model

// SubPolicy is a reusable client-side split-routing policy for Xray JSON.
type SubPolicy struct {
	ID      int      `json:"id" gorm:"primaryKey"`
	Name    string   `json:"name" gorm:"not null;uniqueIndex"`
	Domains []string `json:"domains" gorm:"serializer:json;not null"`
}

func (p SubPolicy) Routing() map[string]any {
	return map[string]any{"domainStrategy": "AsIs", "rules": []any{
		map[string]any{"type": "field", "domain": p.Domains, "outboundTag": "proxy"},
		map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": "direct"},
	}}
}

// A shared subscription ID represents one downloadable configuration.
type SubPolicyBinding struct {
	SubID    string    `gorm:"primaryKey;column:sub_id"`
	PolicyID int       `gorm:"index;not null"`
	Policy   SubPolicy `gorm:"constraint:OnDelete:RESTRICT"`
}
