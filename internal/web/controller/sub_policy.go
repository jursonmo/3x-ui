package controller

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func registerSubPolicyRoutes(g *gin.RouterGroup) {
	g.GET("", listSubPolicies)
	g.POST("/save", saveSubPolicy)
	g.POST("/bind", bindSubPolicy)
	g.POST("/remove", removeSubPolicy)
}

func listSubPolicies(c *gin.Context) {
	db := database.GetDB().WithContext(c.Request.Context())
	var policies []model.SubPolicy
	var accounts []struct {
		Email    string `json:"email"`
		SubID    string `json:"subId"`
		PolicyID int    `json:"policyId"`
	}
	err := db.Order("name").Find(&policies).Error
	if err == nil {
		err = db.Table("clients").Select("clients.email, clients.sub_id, COALESCE(b.policy_id,0) AS policy_id").Joins("LEFT JOIN sub_policy_bindings b ON b.sub_id = clients.sub_id").Where("clients.sub_id <> ''").Order("clients.email").Scan(&accounts).Error
	}
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	links, err := (&service.SettingService{}).GetPanelSubscriptionLinks(c.Request.Host)
	if !links.Enable || !links.JSONEnable {
		links.JSONURI = ""
	}
	routes := map[int]map[string]any{}
	for _, p := range policies {
		routes[p.ID] = p.Routing()
	}
	c.Header("Cache-Control", "no-store")
	jsonObj(c, gin.H{"accounts": accounts, "policies": policies, "routing": routes, "base": links.JSONURI}, err)
}

var policyDomain = regexp.MustCompile(`^(domain|full):([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func saveSubPolicy(c *gin.Context) {
	var p model.SubPolicy
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 65536)
	err := c.ShouldBindJSON(&p)
	p.Name = strings.TrimSpace(p.Name)
	if err == nil && (p.ID < 0 || p.Name == "" || len(p.Name) > 128 || len(p.Domains) == 0 || len(p.Domains) > 256) {
		err = errors.New("策略名称或域名数量无效")
	}
	for i, d := range p.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if !policyDomain.MatchString(d) || len(strings.SplitN(d, ":", 2)[1]) > 253 {
			err = errors.New("请输入 domain:example.com 或 full:host.example.com")
			break
		}
		p.Domains[i] = d
	}
	if err == nil {
		db := database.GetDB().WithContext(c.Request.Context())
		if p.ID == 0 {
			err = db.Create(&p).Error
		} else {
			res := db.Model(&p).Select("Name", "Domains").Updates(&p)
			err = res.Error
			if err == nil && res.RowsAffected == 0 {
				err = gorm.ErrRecordNotFound
			}
		}
	}
	jsonObj(c, p, err)
}

func bindSubPolicy(c *gin.Context) {
	var req struct {
		SubID    string `json:"subId"`
		PolicyID int    `json:"policyId"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	err := c.ShouldBindJSON(&req)
	if err == nil && (req.SubID == "" || req.PolicyID < 0) {
		err = errors.New("无效的订阅或策略")
	}
	if err == nil {
		err = database.GetDB().WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			var client model.ClientRecord
			if err := tx.Select("id").Where("sub_id = ?", req.SubID).Take(&client).Error; err != nil {
				return err
			}
			if req.PolicyID == 0 {
				return tx.Where("sub_id = ?", req.SubID).Delete(&model.SubPolicyBinding{}).Error
			}
			var p model.SubPolicy
			if err := tx.Select("id").First(&p, req.PolicyID).Error; err != nil {
				return err
			}
			return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "sub_id"}}, DoUpdates: clause.AssignmentColumns([]string{"policy_id"})}).Create(&model.SubPolicyBinding{SubID: req.SubID, PolicyID: req.PolicyID}).Error
		})
	}
	jsonObj(c, nil, err)
}

func removeSubPolicy(c *gin.Context) {
	var req struct {
		ID int `json:"id"`
	}
	err := c.ShouldBindJSON(&req)
	if err == nil && req.ID < 1 {
		err = errors.New("无效的策略")
	}
	if err == nil {
		result := database.GetDB().WithContext(c.Request.Context()).Where("id = ? AND NOT EXISTS (SELECT 1 FROM sub_policy_bindings WHERE policy_id = ?)", req.ID, req.ID).Delete(&model.SubPolicy{})
		err = result.Error
		if err == nil && result.RowsAffected != 1 {
			err = errors.New("策略不存在或仍有订阅绑定")
		}
	}
	jsonObj(c, nil, err)
}
