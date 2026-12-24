// Package backup writes everything a karl holds as one file, and reads it
// back into an empty one. The file is lines of JSON, compressed with zstd,
// and encrypted with age when there are keys to encrypt it to.
// docs/backup.md says what is in it well enough to read it without karl.
//
// Nothing of the cryptography is here: age does it, to public keys, and
// only the holder of a private one reads such a backup.
//
// The last line says how many of each thing there are, and a hash of all
// before it, so a file that is cut or altered is known for one. It is read
// as it comes, and a restore keeps nothing of one that does not hold.
package backup
