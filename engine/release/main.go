// Makes the signing key and the signed list of files that the apps read to find updates.
//
//	release key <key file>                                             creates the key if needed, prints the public half
//	release list <key file> <version> <code> <notes.json> <base url> <name=file>...   writes the list to standard output
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sagernet/sing-box/maple/core"
)

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func seed(file string) []byte {
	text, err := os.ReadFile(file)
	check(err)
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	check(err)
	if len(b) != ed25519.SeedSize {
		check(fmt.Errorf("%s is not a signing key", file))
	}
	return b
}

func main() {
	a := os.Args[1:]
	if len(a) == 2 && a[0] == "key" {
		if _, err := os.Stat(a[1]); os.IsNotExist(err) {
			b := make([]byte, ed25519.SeedSize)
			rand.Read(b)
			check(os.WriteFile(a[1], []byte(base64.StdEncoding.EncodeToString(b)+"\n"), 0o600))
		}
		fmt.Println(base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed(a[1])).Public().(ed25519.PublicKey)))
		return
	}
	if len(a) < 7 || a[0] != "list" {
		check(fmt.Errorf("see the comment in main.go"))
	}
	u := core.Update{Version: a[2], Files: map[string]core.UpdateFile{}}
	var err error
	u.Code, err = strconv.Atoi(a[3])
	check(err)
	notes, err := os.ReadFile(a[4])
	check(err)
	check(json.Unmarshal(notes, &u.Notes))
	for _, x := range a[6:] {
		name, file, _ := strings.Cut(x, "=")
		b, err := os.ReadFile(file)
		check(err)
		sum := sha256.Sum256(b)
		u.Files[name] = core.UpdateFile{URL: strings.TrimRight(a[5], "/") + "/" + filepath.Base(file), Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}
	}
	payload, err := json.Marshal(u)
	check(err)
	list, err := core.SignUpdate(payload, seed(a[1]))
	check(err)
	fmt.Println(string(list))
}
