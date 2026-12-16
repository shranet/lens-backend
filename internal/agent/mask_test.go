package agent

import "testing"

func TestMaskLogPhones(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"to=998941234515", "to=99894***15"},
		{"sent to +998 94 123 45 15", "sent to +99894***15"},
		{"to=79161234567", "to=7916***67"},
		{`{"to":"77011234567","from":"4546"}`, `{"to":"7701***67","from":"4546"}`},
		{"call +447911123456 now", "call +4479***56 now"},
		{"phone_number: 905321234567", "phone_number: 9053***67"},
		{"MSISDN=992901234567", "MSISDN=9929***67"},
		{"total=12345678901 photo=12345678901", "total=12345678901 photo=12345678901"},
		{"to=70078002", "to=7007***02"},
		{"to=77-311-34-54", "to=77***"},
		{`"phone": "(90) 123-45-67"`, `"phone": "90***"`},
		{"tel: 1.017 to=7", "tel: 1.017 to=7"},
		{"user_id=4500 line=192 to=4546", "user_id=4500 line=192 to=4546"},
		{"ts=1734264000123", "ts=1734264000123"},
	} {
		if got := maskLog(tc.in, false); got != tc.want {
			t.Errorf("%q: %q (kutilgan %q)", tc.in, got, tc.want)
		}
		if got := maskLog(tc.in, true); got != tc.in {
			t.Errorf("full_pii %q: %q", tc.in, got)
		}
	}
}
