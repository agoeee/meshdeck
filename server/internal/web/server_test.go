package web

import (
	"net/http/httptest"
	"testing"
)

func TestMissingAssetIsNotThePage(t *testing.T) {
	w := httptest.NewRecorder()
	spa().ServeHTTP(w, httptest.NewRequest("GET", "/assets/gone-123.js", nil))
	if w.Code != 404 {
		t.Fatalf("status %d", w.Code)
	}
}
