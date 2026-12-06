// Package secret seals credentials for storage on disk.
package secret

// Box encrypts and decrypts small secrets.
type Box interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// New returns the platform Box: DPAPI (CurrentUser) on Windows, a
// reversible non-secure dev box elsewhere.
func New() Box { return newBox() }
