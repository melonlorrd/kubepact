package registry

import (
	"reflect"
	"testing"
)

func TestBearerParams(t *testing.T) {
	tests := []struct {
		name       string
		challenges []string
		want       map[string]string
		ok         bool
	}{
		{"plain", []string{`Bearer realm="https://a/token",service="a"`}, map[string]string{"realm": "https://a/token", "service": "a"}, true},
		{"commas in a value", []string{`Bearer realm="https://a/t",scope="repository:x:pull,push",service="a"`}, map[string]string{"realm": "https://a/t", "scope": "repository:x:pull,push", "service": "a"}, true},
		{"lower case scheme", []string{`bearer realm="r"`}, map[string]string{"realm": "r"}, true},
		{"upper case scheme and keys", []string{`BEARER Realm="r",SERVICE="s"`}, map[string]string{"realm": "r", "service": "s"}, true},
		{"spaces", []string{`Bearer   realm="r" ,  service="s"`}, map[string]string{"realm": "r", "service": "s"}, true},
		{"escaped quote", []string{`Bearer error="a \"b\", c",realm="r"`}, map[string]string{"error": `a "b", c`, "realm": "r"}, true},
		{"bare token", []string{`Bearer realm="r",service=s`}, map[string]string{"realm": "r", "service": "s"}, true},
		{"basic first", []string{`Basic realm="x"`, `Bearer realm="r"`}, map[string]string{"realm": "r"}, true},
		{"only basic", []string{`Basic realm="x"`}, nil, false},
		{"none", nil, nil, false},
		{"unterminated quote", []string{`Bearer realm="r`}, map[string]string{"realm": "r"}, true},
		{"scheme only", []string{`Bearer`}, map[string]string{}, true},
	}
	for _, tc := range tests {
		got, ok := bearerParams(tc.challenges)
		if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v %v, want %v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}
