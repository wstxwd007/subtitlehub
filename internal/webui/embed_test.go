package webui

import (
	"strings"
	"testing"
)

func TestBundleIDMatchesFingerprintAsset(t *testing.T) {
	bundle := BundleID()
	if !strings.HasPrefix(bundle, "index-") || !strings.HasSuffix(bundle, ".js") {
		t.Fatalf("BundleID() = %q, want fingerprinted index JavaScript asset", bundle)
	}
}
