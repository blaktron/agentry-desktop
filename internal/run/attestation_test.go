package run

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/trust"
	"github.com/blaktron/agentry/pkg/apiclient"
	"github.com/blaktron/agentry/pkg/attest"

	"github.com/blaktron/agentry-desktop/internal/registry"
)

// signingRegistry advertises keys and serves an attestation signer made for
// signedDigest.
type signingRegistry struct {
	keys   []trust.SigningKey
	signer *ecdsa.PrivateKey
}

const signedDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"

// signingKey is a new key and the entry a registry advertises for it, with
// the day it was retired or "" for one in use.
func signingKey(t *testing.T, retiredAt string) (*ecdsa.PrivateKey, trust.SigningKey) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	k := trust.SigningKey{
		KeyID: attest.KeyIDFor(&priv.PublicKey), Algorithm: "ecdsa-p256", Status: trust.KeyStatusActive,
		PublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
	}
	if retiredAt != "" {
		k.Status, k.RetiredAt = trust.KeyStatusRetired, retiredAt
	}
	return priv, k
}

func (r *signingRegistry) start(t *testing.T) *Signature {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/agentry/signing-keys.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(trust.KeySet{Keys: r.keys})
	})
	mux.HandleFunc("/att", func(w http.ResponseWriter, _ *http.Request) {
		payload, err := json.Marshal(attest.BuildStatement("test", "acme/demo", "1.0.0", signedDigest, "", "upload",
			attest.ScanRunRef{ID: "run-1", RulesetVer: "1.0.0", ReportDigest: "sha256:0"}, 1))
		if err != nil {
			t.Error(err)
		}
		sum := sha256.Sum256(attest.PAE(attest.PayloadType, payload))
		sig, err := ecdsa.SignASN1(rand.Reader, r.signer, sum[:])
		if err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(attest.DSSEEnvelope{
			PayloadType: attest.PayloadType, Payload: base64.StdEncoding.EncodeToString(payload),
			Signatures: []attest.DSSESignature{{KeyID: attest.KeyIDFor(&r.signer.PublicKey), Sig: base64.StdEncoding.EncodeToString(sig)}},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	att := "/att"
	return &Signature{Registry: srv.URL, Ref: "acme/demo@1.0.0", Namespace: "acme", Name: "demo", Version: "1.0.0", resolve: &apiclient.ResolveResult{AttestationUrl: &att}}
}

// A run of a release a retired key signed goes ahead and says so, in the
// CLI's line; one signed by a key in use says nothing of it.
func TestARunSaysARetiredKeySigned(t *testing.T) {
	isolateRunEnv(t)
	old, retired := signingKey(t, "2026-09-20T10:00:00Z")
	current, active := signingKey(t, "")
	r := &signingRegistry{keys: []trust.SigningKey{retired, active}, signer: old}
	sig := r.start(t)
	var log strings.Builder
	att, err := verifyRunAttestation(context.Background(), sig, signedDigest, false, false, &log)
	if err != nil || !att.Verified {
		t.Fatalf("%+v, %v", att, err)
	}
	if want := "attestation: verified (key " + retired.KeyID + ")\n  signed by a retired key (retired 2026-09-20)\n"; !strings.HasPrefix(log.String(), want) {
		t.Fatalf("the run's log:\n%s\nwant it to begin:\n%s", log.String(), want)
	}
	r.signer = current
	log.Reset()
	if _, err := verifyRunAttestation(context.Background(), sig, signedDigest, false, false, &log); err != nil || strings.Contains(log.String(), "retired") {
		t.Fatalf("a key in use: %v\n%s", err, log.String())
	}
}

// A release signed by a key the registry added since the pins were made is
// refused with the verification's own account of the change, and no second
// advice after it.
func TestARunRefusalAfterAKeyChangeIsTheVerificationsOwn(t *testing.T) {
	isolateRunEnv(t)
	first, pinned := signingKey(t, "")
	r := &signingRegistry{keys: []trust.SigningKey{pinned}, signer: first}
	sig := r.start(t)
	if _, err := verifyRunAttestation(context.Background(), sig, signedDigest, false, false, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	next, added := signingKey(t, "")
	r.keys, r.signer = append(r.keys, added), next
	_, err := verifyRunAttestation(context.Background(), sig, signedDigest, false, false, &strings.Builder{})
	att := registry.VerifyAttestation(context.Background(), sig.Registry, "", "/att", signedDigest)
	if !att.KeyRotated || !strings.Contains(att.Detail, "re-pin") {
		t.Fatalf("fixture: the keys did not change since the pin: %+v", att)
	}
	if want := "attestation " + string(att.State) + " for acme/demo@1.0.0: " + att.Detail + " — refusing to run"; err == nil || err.Error() != want {
		t.Fatalf("refusal = %v\nwant      %s", err, want)
	}
}
