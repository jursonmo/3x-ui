package sub

import (
	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAccountPolicyIsolationOnRefresh(t *testing.T) {
	seedSubDB(t)
	seedSubInbound(t, "first", "one", 4912, 1, dnsTestStream)
	seedSubInbound(t, "second", "two", 4913, 2, dnsTestStream)
	db := database.GetDB()
	p := model.SubPolicy{Name: "Google", Domains: []string{"domain:google.com"}}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	b := model.SubPolicyBinding{SubID: "first", PolicyID: p.ID}
	if err := db.Create(&b).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	controller := NewSUBController(router.Group("/"), WithSUBJsonEnabled(true), WithSUBJsonAlwaysArray(true), WithSUBJsonRoutingRules(bakedRoutingPayload))
	fetch := func(id string) (map[string]any, string) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/json/"+id, nil))
		if w.Code != 200 {
			t.Fatalf("status %d", w.Code)
		}
		return parseSubJsonDocs(t, w.Body.String())[0], w.Body.String()
	}
	globalDoc, _ := fetch("second")
	check := func(want string) {
		t.Helper()
		doc, body := fetch("first")
		if !slices.Equal(ruleSignatures(t, doc), []string{"domain->proxy", "network->direct"}) || !strings.Contains(body, want) {
			t.Fatalf("invalid assigned routing %v", doc["routing"])
		}
		download, err := controller.renderSubscriptionDownload(t.Context(), "first", "json", SubscriptionDownloadTarget{RequestHost: "sub.example.com"})
		if err != nil {
			t.Fatal(err)
		}
		downloadDoc := parseSubJsonDocs(t, download)[0]
		if !reflect.DeepEqual(downloadDoc["routing"], doc["routing"]) {
			t.Fatalf("download routing differs from public subscription: %v", downloadDoc["routing"])
		}
		other, body := fetch("second")
		if strings.Contains(body, want) || !reflect.DeepEqual(other["routing"], globalDoc["routing"]) {
			t.Fatalf("policy leaked %v", other["routing"])
		}
	}
	check("domain:google.com")
	p.Domains = []string{"full:chatgpt.com"}
	if err := db.Save(&p).Error; err != nil {
		t.Fatal(err)
	}
	check("full:chatgpt.com")
	if err := db.Delete(&b).Error; err != nil {
		t.Fatal(err)
	}
	doc, _ := fetch("first")
	if !reflect.DeepEqual(doc["routing"], globalDoc["routing"]) {
		t.Fatal("global routing was not restored")
	}
}
