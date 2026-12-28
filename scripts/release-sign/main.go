// Command release-sign signs or generates the key for m@m Gateway release
// manifests. The private key stays outside the repository and is supplied to
// CI through the MAM_RELEASE_SIGNING_KEY secret.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"flag"
	"fmt"
	"os"
)

func main() {
	keyPath := flag.String("key", "", "path to an Ed25519 PKCS#8 private key PEM")
	inPath := flag.String("in", "", "manifest file to sign")
	outPath := flag.String("out", "", "signature output path")
	gen := flag.Bool("gen", false, "generate a new private key at -key and print its public key")
	pubOnly := flag.Bool("pubkey", false, "print the raw base64 public key for -key")
	flag.Parse()

	if *gen {
		if *keyPath == "" {
			fatal("-gen requires -key")
		}
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fatal("generate key: %v", err)
		}
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			fatal("marshal key: %v", err)
		}
		out := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
		if err := os.WriteFile(*keyPath, out, 0o600); err != nil {
			fatal("write key: %v", err)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
		return
	}

	keyBytes, err := os.ReadFile(*keyPath)
	if err != nil {
		fatal("read key: %v", err)
	}
	block, _ := pem.Decode(keyBytes)
	if block == nil {
		fatal("private key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		fatal("parse private key: %v", err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		fatal("key is not Ed25519")
	}
	if *pubOnly {
		fmt.Println(base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
		return
	}
	if *inPath == "" || *outPath == "" {
		fatal("signing requires -in and -out")
	}
	manifest, err := os.ReadFile(*inPath)
	if err != nil {
		fatal("read manifest: %v", err)
	}
	sig := ed25519.Sign(priv, manifest)
	if err := os.WriteFile(*outPath, sig, 0o644); err != nil {
		fatal("write signature: %v", err)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "release-sign: "+format+"\n", args...)
	os.Exit(1)
}
