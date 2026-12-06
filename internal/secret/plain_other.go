//go:build !windows

package secret

import (
	"bytes"
	"errors"
)

// DEV/TEST ONLY: haikuclient ships for Windows. This box performs NO
// encryption; it exists so non-Windows development and tests can run.
const plainPrefix = "plain:"

type plainBox struct{}

func newBox() Box { return plainBox{} }

func (plainBox) Seal(plain []byte) ([]byte, error) {
	return append([]byte(plainPrefix), plain...), nil
}

func (plainBox) Open(sealed []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(sealed, []byte(plainPrefix))
	if !ok {
		return nil, errors.New("secret: not a plain box value")
	}
	return rest, nil
}
