package updater

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallRollbackWhenRestartFails(t *testing.T) {
	dir := t.TempDir()
	staged, target, backup := filepath.Join(dir, "next"), filepath.Join(dir, "current"), filepath.Join(dir, "previous")
	for file, content := range map[string]string{staged: "updated", target: "original"} {
		if err := os.WriteFile(file, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	launchErr := errors.New("restart failed")
	err := replaceAndReopen(staged, target, backup, func(path string) error {
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != "updated" {
			t.Fatalf("restart did not receive the updated installation: %q, %v", raw, err)
		}
		return launchErr
	})
	if !errors.Is(err, launchErr) {
		t.Fatalf("expected restart error, got %v", err)
	}
	if raw, err := os.ReadFile(target); err != nil || string(raw) != "original" {
		t.Fatalf("previous installation was not restored: %q, %v", raw, err)
	}
}

func TestVerifiedPackageIsCheckedAgainBeforeInstallation(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	originalKey := releasePublicKey
	releasePublicKey = base64.StdEncoding.EncodeToString(der)
	t.Cleanup(func() { releasePublicKey = originalKey })
	work := t.TempDir()
	const asset = "GoWrite.dmg"
	const version = "v1.0.0"
	packageFile := filepath.Join(work, asset)
	contents := []byte("verified package")
	manifest := []byte(fmt.Sprintf("# GoWrite %s\n%x  %s\n", version, sha256.Sum256(contents), asset))
	proof, err := json.Marshal(manifestProof{Manifest: manifest, Signature: ed25519.Sign(priv, manifest)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, proofFile), proof, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packageFile, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedPackage(work, asset, version); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packageFile, []byte("changed package"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedPackage(work, asset, version); err == nil {
		t.Fatal("the changed package was accepted")
	}
}

func TestPortableUpdateOnlyExtractsExecutable(t *testing.T) {
	dir := t.TempDir()
	var buffer bytes.Buffer
	zipWriter := zip.NewWriter(&buffer)
	for _, name := range []string{"GoWrite.exe", "README.txt"} {
		entry, err := zipWriter.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "portable.zip")
	if err := os.WriteFile(archive, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "staged.exe")
	if err := extractWindowsExecutable(archive, dest); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(dest); err != nil || string(raw) != "GoWrite.exe" {
		t.Fatalf("unexpected executable: %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an unrelated file was extracted: %v", err)
	}
}
