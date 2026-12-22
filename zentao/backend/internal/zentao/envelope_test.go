package zentao

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDecodeEnvelopeDoubleEncoded(t *testing.T) {
	body := []byte(`{"status":"success","data":"{\"bugs\":[{\"id\":\"1\"}]}","md5":"x"}`)
	inner, err := DecodeEnvelope(body)
	if err != nil {
		t.Fatal(err)
	}
	var value struct {
		Bugs []map[string]string `json:"bugs"`
	}
	if err := json.Unmarshal(inner, &value); err != nil || len(value.Bugs) != 1 {
		t.Fatalf("%v %v", err, value)
	}
}

func TestDecodeEnvelopeRawObject(t *testing.T) {
	body := []byte(`{"status":"success","data":{"user":{"account":"qa"}}}`)
	inner, err := DecodeEnvelope(body)
	if err != nil {
		t.Fatal(err)
	}
	var value struct {
		User struct {
			Account string `json:"account"`
		} `json:"user"`
	}
	if err := json.Unmarshal(inner, &value); err != nil || value.User.Account != "qa" {
		t.Fatalf("%v %v", err, value)
	}
}

func TestDecodeEnvelopeFlatObject(t *testing.T) {
	inner, err := DecodeEnvelope([]byte(`{"status":"success","user":{"account":"qa"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(inner) == 0 {
		t.Fatal("empty")
	}
}

func TestDecodeEnvelopeLoginRedirect(t *testing.T) {
	body := []byte(`<html><script>self.location='/pro/user-login-L3Byby8=.html';</script>`)
	if _, err := DecodeEnvelope(body); !errors.Is(err, ErrLoginRequired) {
		t.Fatalf("want ErrLoginRequired, got %v", err)
	}
}

func TestDecodeEnvelopeFailureStatus(t *testing.T) {
	body := []byte(`{"status":"fail","data":"{}"}`)
	if _, err := DecodeEnvelope(body); !errors.Is(err, ErrUpstream) {
		t.Fatalf("want ErrUpstream, got %v", err)
	}
}

func TestDecodeEnvelopeEmpty(t *testing.T) {
	if _, err := DecodeEnvelope([]byte("  ")); !errors.Is(err, ErrUpstream) {
		t.Fatalf("want ErrUpstream, got %v", err)
	}
}
