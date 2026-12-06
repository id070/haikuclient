package imapclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"

	"github.com/emersion/go-imap/v2"
)

// Kind classifies an error for the UI (see internal/errtext) and the sync loop.
type Kind string

const (
	KindAuth     Kind = "auth"
	KindNetwork  Kind = "network"
	KindTimeout  Kind = "timeout"
	KindTLS      Kind = "tls"
	KindProtocol Kind = "protocol"
)

// Error is returned by Dial for every failure and by Conn methods for most.
type Error struct {
	Kind Kind
	Err  error
}

func (e *Error) Error() string    { return "imap " + string(e.Kind) + ": " + e.Err.Error() }
func (e *Error) Unwrap() error    { return e.Err }
func (e *Error) IMAPKind() string { return string(e.Kind) }

// ErrNoMessage is returned (wrapped in *Error) by FetchRaw when the UID does
// not exist in the selected folder, e.g. because it was expunged meanwhile.
var ErrNoMessage = errors.New("imapclient: no such message")

// phase says which step produced an error; it decides how imap.Error and
// otherwise unclassified errors are mapped.
type phase int

const (
	phaseConnect  phase = iota // TCP connect
	phaseTLS                   // implicit-TLS handshake
	phaseStartTLS              // greeting, STARTTLS command and its handshake
	phaseLogin                 // greeting + LOGIN
	phaseCommand               // anything after LOGIN
)

// classify wraps err into *Error. ctxErr is the context error of the
// operation (nil if the context is still live); when the operation was cut
// short by its context, that cause wins over whatever I/O error resulted from
// closing the socket.
func classify(err error, ctxErr error, p phase) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if ctxErr != nil {
		return ctxError(ctxErr)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{KindTimeout, err}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{KindNetwork, err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &Error{KindTimeout, err}
	}
	var ie *imap.Error
	if errors.As(err, &ie) {
		switch p {
		case phaseStartTLS:
			// STARTTLS refused: the server offers no encryption.
			return &Error{KindTLS, err}
		case phaseLogin:
			switch {
			case ie.Code == imap.ResponseCodeUnavailable:
				return &Error{KindNetwork, err}
			case ie.Code == imap.ResponseCodeAuthenticationFailed,
				ie.Code == imap.ResponseCodeAuthorizationFailed,
				ie.Code == imap.ResponseCodeExpired,
				ie.Type == imap.StatusResponseTypeNo:
				return &Error{KindAuth, err}
			}
		}
		return &Error{KindProtocol, err}
	}
	// Anything failing an implicit-TLS handshake (EOF, garbage instead of a
	// ServerHello) is most likely a TLS/port mismatch.
	if isTLSError(err) || p == phaseTLS {
		return &Error{KindTLS, err}
	}
	return &Error{KindNetwork, err}
}

func ctxError(ctxErr error) *Error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return &Error{KindTimeout, ctxErr}
	}
	return &Error{KindNetwork, ctxErr}
}

func isTLSError(err error) bool {
	var (
		rhe   tls.RecordHeaderError
		alert tls.AlertError
		cve   *tls.CertificateVerificationError
		uae   x509.UnknownAuthorityError
		he    x509.HostnameError
		cie   x509.CertificateInvalidError
		sre   x509.SystemRootsError
	)
	return errors.As(err, &rhe) || errors.As(err, &alert) || errors.As(err, &cve) ||
		errors.As(err, &uae) || errors.As(err, &he) || errors.As(err, &cie) || errors.As(err, &sre)
}
