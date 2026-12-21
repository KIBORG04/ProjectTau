package controller

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBallotCookie(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "https://example.test/", nil)
	if ballotIdentity(c, "secret", false) != "" {
		t.Fatal("missing cookie accepted")
	}
	id := ballotIdentity(c, "secret", true)
	cookie := w.Result().Cookies()[0]
	c.Request.AddCookie(cookie)
	if !cookie.HttpOnly || !cookie.Secure || id == "" || ballotIdentity(c, "secret", false) != id || ballotIdentity(c, "other", false) != "" {
		t.Fatal("cookie verification")
	}
}
func TestCardVoteRejectsInvalid(t *testing.T) {
	for _, tc := range []struct {
		site, body string
		code       int
	}{
		{"cross-site", `{"kind":"phrase","id":1,"value":1}`, 403},
		{"same-origin", `{"kind":"phrase","id":1,"value":2}`, 400},
		{"same-origin", `{"kind":"other","id":1,"value":1}`, 400},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Card-Vote", "1")
		c.Request.Header.Set("Sec-Fetch-Site", tc.site)
		cardVote(c)
		if c.Writer.Status() != tc.code {
			t.Fatal(c.Writer.Status())
		}
	}
}
