package backup

// The keys a backup is written to and read with, which are age's, and how a
// file that has been encrypted to them is told from one that has not.

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
)

// howToMake says how a key is made.
const howToMake = "make one with 'age-keygen -pq' (age 1.3 or later), " +
	"keep the private key somewhere else, and give karl the public one " +
	"as a line 'backup-key age1pq1...'"

// sealedBegins is what an age file begins with.
const sealedBegins = "age-encryption.org/"

// Sealed says whether a file is encrypted, by its first bytes. One that
// is neither that nor a backup is read as it is, and refused there.
func Sealed(file io.ReaderAt) (bool, error) {
	head := make([]byte, len(sealedBegins))
	n, err := file.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return false, fmt.Errorf("backup: %w", err)
	}
	return string(head[:n]) == sealedBegins, nil
}

// Recipients are the public keys given, each as age writes one. Only the
// post-quantum sort is taken, since age has retired the other. With no
// keys there are none, and a backup to none is not encrypted.
func Recipients(keys []string) ([]age.Recipient, error) {
	var all []age.Recipient
	for _, key := range keys {
		some, err := age.ParsePostQuantumRecipients(
			strings.NewReader(key + "\n"))
		if err != nil {
			return nil, fmt.Errorf("backup: %.20q is no "+
				"post-quantum public key of age: %s", key,
				howToMake)
		}
		all = append(all, some...)
	}
	return all, nil
}

// Identities are the private keys read from a file of age's. What is read
// is in no error, since it is a secret.
func Identities(from io.Reader) ([]age.Identity, error) {
	all, err := age.ParseIdentities(from)
	if err != nil {
		return nil, errors.New("backup: that is no private key " +
			"of age: give the file age-keygen made, or its lines")
	}
	return all, nil
}
