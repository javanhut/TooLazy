// Package remote lets the person's own phone give TooLazy tasks from anywhere, over a
// private network such as Tailscale. docs/REMOTE.md has the protocol and the threats
// it's made for.
//
// It's off until the person turns it on at the Mac. Then it listens on one private
// address, and speaks TLS 1.3 only. Both ends prove who they are with a key: the phone
// knows the Mac's from the code it scanned, and the Mac only lets in phones that the
// person paired, with a click at the Mac.
package remote

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"time"
)

// Vault keeps one secret, such as an item in the keychain.
type Vault interface {
	Exists() bool
	Read() (string, error)
	Save(value string) error
}

// device is a paired phone.
type device struct {
	// ID is the fingerprint of the key it connects with.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Approver is the public key that signs its approvals. The phone only uses the
	// other half after a fingerprint, a face or its PIN.
	Approver []byte    `json:"approver"`
	Paired   time.Time `json:"paired"`
	Seen     time.Time `json:"seen"`
}

// record is everything kept between runs. All of it is in the keychain, and not only
// the key, so that nothing else on the Mac can add a phone to a file.
type record struct {
	On bool `json:"on"`
	// Listen is an address the person chose, or "" for the one from Tailscale.
	Listen  string   `json:"listen,omitempty"`
	Key     []byte   `json:"key"`
	Devices []device `json:"devices"`
}

func load(vault Vault) (record, error) {
	var kept record
	if !vault.Exists() {
		return kept, nil
	}
	text, err := vault.Read()
	if err != nil || text == "" {
		return kept, err
	}
	if err := json.Unmarshal([]byte(text), &kept); err != nil {
		return record{}, errors.New("what's in the keychain for remote access can't be read")
	}
	return kept, nil
}

func (r record) save(vault Vault) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return vault.Save(string(data))
}

// copied is a record whose devices can change without changing this one's.
func (r record) copied() record {
	r.Devices = slices.Clone(r.Devices)
	return r
}

func newKey() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return x509.MarshalPKCS8PrivateKey(key)
}

// certificate wraps the Mac's key for TLS. Phones only look at the key.
func certificate(der []byte) (cert tls.Certificate, id string, err error) {
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return cert, "", errors.New("the key for remote access is damaged")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return cert, "", errors.New("the key for remote access is of another kind")
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "TooLazy"},
		NotBefore: time.Unix(0, 0), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	signed, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return cert, "", err
	}
	leaf, err := x509.ParseCertificate(signed)
	if err != nil {
		return cert, "", err
	}
	return tls.Certificate{Certificate: [][]byte{signed}, PrivateKey: key, Leaf: leaf}, fingerprint(leaf), nil
}

// fingerprint names a key: the SHA-256 of the public half.
func fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// p256 is the only kind of key phones may use.
func p256(public any) (*ecdsa.PublicKey, bool) {
	key, ok := public.(*ecdsa.PublicKey)
	return key, ok && key.Curve == elliptic.P256()
}

func parseApprover(der []byte) (*ecdsa.PublicKey, error) {
	public, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("not a public key")
	}
	key, ok := p256(public)
	if !ok {
		return nil, errors.New("not a P-256 key")
	}
	return key, nil
}
