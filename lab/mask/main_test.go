package main

import (
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	for _, field := range []string{"data", "stringData"} {
		for _, payload := range []string{"\n  key: CANARY", " {key: CANARY}", "\n  key: |\n    CANARY"} {
			data := []byte("apiVersion: v1\nkind: Secret\nmetadata: {name: sample}\n" + field + ":" + payload + "\n")
			out, err := mask(data)
			if strings.Contains(string(out), "CANARY") || (err != nil && len(out) != 0) || (err != nil && !strings.Contains(payload, "|")) {
				t.Fatal("unsafe output or rejection of supported render")
			}
		}
	}
}
