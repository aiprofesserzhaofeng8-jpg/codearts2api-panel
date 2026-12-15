package trae

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"codearts2api/internal/provider"
)

func TestRewardDeviceHintRequires9095(t *testing.T) {
	for _, code := range []string{"9095", "9074", "19095"} {
		t.Run(code, func(t *testing.T) {
			claims := 0
			c := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == CheckinClaimPath {
					claims++
					_, _ = w.Write([]byte(`{"code":` + code + `,"message":"SECRET"}`))
					return
				}
				_, _ = w.Write([]byte(`{"enable":true,"checked_in":false}`))
			})
			result, err := c.ClaimDaily(t.Context(), fixtureCredentials())
			var pe *provider.Error
			if claims != 1 || result.Confirmed() || !errors.As(err, &pe) || pe.Code != code {
				t.Fatal(claims, result, err)
			}
			message := err.Error()
			if !strings.Contains(message, "HTTP 200") || strings.Contains(message, "SECRET") || strings.Contains(message, "该设备今日可能已签到") != (code == "9095") {
				t.Fatal(claims, result, err)
			}
		})
	}
}
