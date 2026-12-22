package vfs

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"syscall"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// UserError is an error worded for the person using the app, with the
// technical cause kept for the details line.
type UserError struct {
	Message string
	Detail  string
	// missing: it words a "no such file or folder" error (IsNotFound
	// still recognises it after the rewording).
	missing bool
	// signIn: a cloud drive that has to be signed in to (NeedsSignIn).
	signIn bool
}

// NeedsSignIn says err is a cloud drive that isn't signed in on this
// computer, reworded or not.
func NeedsSignIn(err error) bool {
	var ue *UserError
	return errors.Is(err, drives.ErrSignIn) || errors.As(err, &ue) && ue.signIn
}

func (e *UserError) Error() string {
	if e.Detail != "" {
		return i18n.T("err.withDetail", e.Message, e.Detail)
	}
	return e.Message
}

func userErr(msg string, cause error) *UserError {
	ue := &UserError{Message: msg}
	if cause != nil {
		ue.Detail = cause.Error()
	}
	return ue
}

// NTSTATUS codes the app explains.
const (
	statusAccessDenied       = 0xC0000022
	statusObjectNameNotFound = 0xC0000034
	statusObjectPathNotFound = 0xC000003A
	statusLogonFailure       = 0xC000006D
	statusAccountRestriction = 0xC000006E
	statusPasswordExpired    = 0xC0000071
	statusAccountDisabled    = 0xC0000072
	statusBadNetworkName     = 0xC00000CC
	statusNotSupported       = 0xC00000BB
	statusAccountLockedOut   = 0xC0000234
)

// Humanize turns a network or protocol error into a sentence a user can act
// on. port is the port that was tried, for the "port closed" case.
func Humanize(err error, port int) *UserError {
	ue := humanize(err, port)
	if ue != nil && !ue.missing && IsNotFound(err) {
		ue.missing = true
	}
	return ue
}

func humanize(err error, port int) *UserError {
	if err == nil {
		return nil
	}
	var ue *UserError
	if errors.As(err, &ue) {
		return ue
	}
	if ue := humanizeRemote(err); ue != nil {
		return ue
	}
	if errors.Is(err, drives.ErrSignIn) {
		return &UserError{Message: i18n.T("drive.err.signIn"), signIn: true}
	}
	if errors.Is(err, drives.ErrOff) {
		return &UserError{Message: i18n.T("drive.err.off")}
	}
	if errors.Is(err, drives.ErrNoProgram) {
		return &UserError{Message: i18n.T("drive.err.noProgram")}
	}

	var re *smb2.ResponseError
	if errors.As(err, &re) {
		switch re.Code {
		case statusLogonFailure:
			return userErr(i18n.T("vfs.err.badCredentials"), err)
		case statusAccountLockedOut:
			return userErr(i18n.T("vfs.err.accountLocked"), err)
		case statusAccountDisabled, statusAccountRestriction:
			return userErr(i18n.T("vfs.err.accountDisabled"), err)
		case statusPasswordExpired:
			return userErr(i18n.T("vfs.err.passwordExpired"), err)
		case statusBadNetworkName:
			return userErr(i18n.T("vfs.err.badShare"), err)
		case statusAccessDenied:
			return userErr(i18n.T("vfs.err.shareAccessDenied"), err)
		case statusObjectNameNotFound, statusObjectPathNotFound:
			return userErr(i18n.T("vfs.err.pathNotFound"), err)
		case statusNotSupported:
			return userErr(i18n.T("vfs.err.smbNotSupported"), err)
		}
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return userErr(i18n.T("vfs.err.hostNotFound"), err)
	}

	var certErr x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var invalidErr x509.CertificateInvalidError
	if errors.As(err, &certErr) || errors.As(err, &hostErr) || errors.As(err, &invalidErr) ||
		strings.Contains(err.Error(), "x509:") || strings.Contains(err.Error(), "certificate") {
		return userErr(i18n.T("vfs.err.tlsVerify"), err)
	}
	if strings.Contains(err.Error(), "server gave HTTP response to HTTPS client") {
		return userErr(i18n.T("vfs.err.httpsNotSupported"), err)
	}
	if strings.Contains(err.Error(), "first record does not look like a TLS handshake") ||
		strings.Contains(err.Error(), "tls: ") {
		return userErr(i18n.T("vfs.err.tlsHandshake"), err)
	}

	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return userErr(i18n.T("vfs.err.timeout"), err)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return userErr(i18n.T("vfs.err.timeout"), err)
	}
	if errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(err.Error(), "actively refused") ||
		strings.Contains(err.Error(), "connection refused") {
		if port > 0 {
			return userErr(i18n.T("vfs.err.refusedPort", port), err)
		}
		return userErr(i18n.T("vfs.err.refused"), err)
	}
	if strings.Contains(err.Error(), "network is unreachable") || strings.Contains(err.Error(), "no route to host") ||
		strings.Contains(err.Error(), "unreachable") {
		return userErr(i18n.T("vfs.err.unreachable"), err)
	}
	if errors.Is(err, syscall.ECONNRESET) || strings.Contains(err.Error(), "forcibly closed") ||
		strings.Contains(err.Error(), "connection reset") {
		return userErr(i18n.T("vfs.err.reset"), err)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return Humanize(urlErr.Err, port)
	}
	if errors.Is(err, os.ErrNotExist) {
		return userErr(i18n.T("vfs.err.pathNotFound"), err)
	}
	if errors.Is(err, os.ErrPermission) {
		return userErr(i18n.T("vfs.err.accessDenied"), err)
	}
	return userErr(i18n.T("vfs.err.connectFailed"), err)
}

func httpStatusErr(code int, protocol string) *UserError {
	switch {
	case code == 401:
		return &UserError{Message: i18n.T("vfs.err.badCredentials"), Detail: fmt.Sprintf("HTTP %d", code)}
	case code == 403:
		return &UserError{Message: i18n.T("vfs.err.accessDenied"), Detail: fmt.Sprintf("HTTP %d", code)}
	case code == 404:
		return &UserError{Message: i18n.T("vfs.err.pathCheck"), Detail: fmt.Sprintf("HTTP %d", code), missing: true}
	case code == 405 || code == 501:
		if protocol == "WebDAV" {
			return &UserError{Message: i18n.T("vfs.err.notWebdav"), Detail: fmt.Sprintf("HTTP %d", code)}
		}
		return &UserError{Message: i18n.T("vfs.err.unsupportedRequest"), Detail: fmt.Sprintf("HTTP %d", code)}
	case code >= 500:
		return &UserError{Message: i18n.T("vfs.err.internalError"), Detail: fmt.Sprintf("HTTP %d", code)}
	default:
		return &UserError{Message: i18n.T("vfs.err.serverError"), Detail: fmt.Sprintf("HTTP %d", code)}
	}
}
