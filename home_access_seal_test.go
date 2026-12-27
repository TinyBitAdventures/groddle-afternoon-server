package main

import (
	"reflect"
	"testing"
)

// sealedBySite is what the site's PlaceAccess::passClaims sealed ({"apartment:2":"locked","model:1":"open"}).
const sealedBySite = "ZW_1fEmkQN2x3iITwOYhJnJbE8gI85RnpkbmJsfobavEHMPUKJB6HkX60cXJtBFgKsgwYcUlw7M-Oa2kYJJVGjKdpN-hqnn7npMlLQXsGbA4SNvVAIyaM4roSVBTyeS7xtAlkNJtiqC3Qscscw-VAQW4W7B8dfpOmZw6NjHro01t5Qrr_Fl07ThMVaX-XHtC41F4Oudzif6FU0KWC8H3rhnQxSIRh2u_a-cCWWMHoLXfmJUjhOsaE4RwbDLjiayTQ0Gqda0uuIcWCRJUBtg9UKazoYjpN2U1PKLRYgOqdppCVj_TZWEhUQi0QgP8h91FfMEfZ0GPYYGr1Rc1ecY-vvcPaSucxO8yKXFasKVNzNMTVnELwa3oUA9ChlE"

func TestTheSettingsSealedInAPassAreOpened(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	if got := openAccess(secret, sealedBySite); !reflect.DeepEqual(got, map[string]string{"apartment:2": "locked", "model:1": "open"}) {
		t.Fatalf("%v", got)
	}
	for _, bad := range []string{"", "AAAA", sealedBySite[1:], sealedBySite[:len(sealedBySite)-4]} {
		if got := openAccess(secret, bad); got != nil {
			t.Fatalf("%q: %v", bad, got)
		}
	}
	if openAccess([]byte("another secret of thirty-two bytes"), sealedBySite) != nil {
		t.Fatal("another secret opens it")
	}
}

// A hidden home that is locked is locked to a visitor whose pass can't say so in the clear.
func TestAHiddenHomesDoorIsHeldToItsSealedSetting(t *testing.T) {
	saved := homeAccessSealed
	homeAccessSealed = func(_ []byte, acx string) map[string]string {
		if acx != "x" {
			return nil
		}
		return map[string]string{"apartment:1": "locked", "nonsense": "open"}
	}
	defer func() { homeAccessSealed = saved }()
	r := newRoomsRig(t, apt(210, 0), apt(220, 1))
	bo := r.connect(9, "Bo")
	r.do(bo, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": 9, "o": 7, "name": "Ada", "keys": []string{}, "acc": map[string]string{"apartment": "open"}, "acx": "x", "iat": r.now.Unix(), "exp": r.now.Unix() + 600})})
	drain(bo)
	p := r.m.pass(9, 7)
	if got := []string{r.m.accessOf(7, "apartment", p), r.m.accessOf(7, "apartment:1", p), r.m.accessOf(7, "treehouse", p)}; !reflect.DeepEqual(got, []string{"open", "locked", "knock"}) {
		t.Fatalf("%v", got)
	}
}
