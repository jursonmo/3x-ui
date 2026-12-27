package controller

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestAccountPolicyAdminLifecycle(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "panel.db"))
	if err := database.GetDB().Create(&model.ClientRecord{Email: "one", SubID: "sub-one"}).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	registerSubPolicyRoutes(router.Group("/policies"))
	call := func(method, path string, input any, want bool) any {
		t.Helper()
		b, _ := json.Marshal(input)
		req := httptest.NewRequest(method, "/policies"+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		msg := responseObj(t, w.Body.String())
		if msg["success"] != want {
			t.Fatalf("%s %s: %v", method, path, msg["msg"])
		}
		return msg["obj"]
	}
	p := map[string]any{"name": "Google", "domains": []string{"domain:google.com"}}
	id := call("POST", "/save", p, true).(map[string]any)["id"]
	p["id"] = id
	p["domains"] = []string{"full:chatgpt.com"}
	call("POST", "/save", p, true)
	call("POST", "/save", map[string]any{"name": "bad", "domains": []string{"*"}}, false)
	b := map[string]any{"policyId": id, "subId": "sub-one"}
	call("POST", "/bind", b, true)
	state := call("GET", "", nil, true).(map[string]any)
	row := state["accounts"].([]any)[0].(map[string]any)
	if row["policyId"] != id || row["email"] != "one" {
		t.Fatalf("wrong binding %v", row)
	}
	call("POST", "/remove", p, false)
	b["policyId"] = 0
	call("POST", "/bind", b, true)
	call("POST", "/remove", p, true)
}
