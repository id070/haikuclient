//go:build windows

package secret

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type dpapiBox struct{}

func newBox() Box { return dpapiBox{} }

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeOut(out *windows.DataBlob) []byte {
	res := make([]byte, out.Size)
	if out.Size > 0 {
		copy(res, unsafe.Slice(out.Data, out.Size))
	}
	windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return res
}

func (dpapiBox) Seal(plain []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return takeOut(&out), nil
}

func (dpapiBox) Open(sealed []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(sealed), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return takeOut(&out), nil
}
