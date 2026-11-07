//go:build windows

package biolock

// Windows Hello through WinRT, called over raw COM vtables with go-ole for activation (no cgo):
//
//   - Windows.Security.Credentials.KeyCredentialManager: a Hello key credential named
//     "Argus Desktop session" (RSA-2048, TPM-backed where available). Seal signs a random
//     challenge with it; the AES key is derived from the signature (see biolock.go), so the
//     sealed token opens only after the Hello gesture. The blob sits in the keychain.
//   - Windows.Security.Credentials.UI.UserConsentVerifier (through IUserConsentVerifierInterop so
//     the prompt belongs to Argus's window): availability, and Verify for presence-only checks.
//
// Every WinRT call runs on one locked OS thread in the multithreaded apartment.

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
)

const (
	credName   = "Argus Desktop session"
	blobKey    = "argus-account:session.hello"
	promptWait = 5 * time.Minute
)

var (
	iidKeyCredentialManagerStatics  = ole.NewGUID("{6AAC468B-0EF1-4CE0-8290-4106DA6A63B5}")
	iidKeyCredentialRetrievalResult = ole.NewGUID("{58CD7703-8D87-4249-9B58-F6598CC9644E}")
	iidKeyCredential                = ole.NewGUID("{9585EF8D-457B-4847-B11A-FA960BBDB138}")
	iidKeyCredentialOperationResult = ole.NewGUID("{F53786C1-5261-4CDD-976D-CC909AC71620}")
	iidCryptographicBufferStatics   = ole.NewGUID("{320B7E22-3CB0-4CDF-8663-1D28910065EB}")
	iidUserConsentVerifierStatics   = ole.NewGUID("{AF4F3F91-564C-4DDC-B8B5-973447627C65}")
	iidUserConsentVerifierInterop   = ole.NewGUID("{39E050C3-4E74-441A-8DC0-B81104DF949C}")
	iidAsyncOpConsentResult         = ole.NewGUID("{FD596FFD-2318-558F-9DBE-D21DF43764A5}") // IAsyncOperation<UserConsentVerificationResult>
	iidAsyncInfo                    = ole.NewGUID("{00000036-0000-0000-C000-000000000046}")

	modole32          = syscall.NewLazyDLL("ole32.dll")
	procCoTaskMemFree = modole32.NewProc("CoTaskMemFree")
	moduser32         = syscall.NewLazyDLL("user32.dll")
	procGetForeground = moduser32.NewProc("GetForegroundWindow")
	procFindWindowW   = moduser32.NewProc("FindWindowW")
	procSetForeground = moduser32.NewProc("SetForegroundWindow")
)

// KeyCredentialStatus / UserConsentVerifierAvailability / UserConsentVerificationResult values.
const (
	kcSuccess           = 0
	kcNotFound          = 2
	kcUserCanceled      = 3
	kcUserPrefersPass   = 4
	kcSecurityDevLocked = 6
	ucAvailable         = 0
	ucVerified          = 0
	ucCanceled          = 6
	optReplaceExisting  = 0
	asyncStarted        = 0
	asyncCompleted      = 1
	asyncCanceled       = 2
)

type helloVault struct {
	store Store
	mu    sync.Mutex
	st    Status
	at    time.Time
}

func newVault(s Store) Vault { return &helloVault{store: s} }

// ---------------- COM plumbing ----------------

type comObj = unsafe.Pointer

func vcall(obj comObj, idx int, args ...uintptr) uint32 {
	vt := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vt, uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return uint32(r)
}

func release(o comObj) {
	if o != nil {
		vcall(o, 2)
	}
}

func hrErr(what string, hr uint32) error {
	if hr == 0 {
		return nil
	}
	return fmt.Errorf("%s failed (0x%08X)", what, hr)
}

// onThread runs f on a locked OS thread with WinRT initialised (multithreaded apartment).
func onThread(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		_ = ole.RoInitialize(1) // S_FALSE / already initialised is fine
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("Windows Hello failed: %v", r)
			}
		}()
		done <- f()
	}()
	return <-done
}

func factory(class string, iid *ole.GUID) (comObj, error) {
	ins, err := ole.RoGetActivationFactory(class, iid)
	if err != nil {
		return nil, err
	}
	return comObj(unsafe.Pointer(ins)), nil
}

// await polls an IAsyncOperation / IAsyncAction until it finishes.
func await(op comObj, limit time.Duration) error {
	var info comObj
	if hr := vcall(op, 0, uintptr(unsafe.Pointer(iidAsyncInfo)), uintptr(unsafe.Pointer(&info))); hr != 0 {
		return hrErr("IAsyncInfo", hr)
	}
	defer release(info)
	end := time.Now().Add(limit)
	for {
		var st int32
		if hr := vcall(info, 7, uintptr(unsafe.Pointer(&st))); hr != 0 {
			return hrErr("async status", hr)
		}
		switch st {
		case asyncCompleted:
			return nil
		case asyncCanceled:
			return ErrCancelled
		case asyncStarted:
		default:
			var code int32
			vcall(info, 8, uintptr(unsafe.Pointer(&code)))
			return hrErr("Windows Hello", uint32(code))
		}
		if time.Now().After(end) {
			vcall(info, 9) // Cancel
			return ErrCancelled
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// resultPtr: GetResults (vtable 8) of an operation whose result is an object.
func resultPtr(op comObj) (comObj, error) {
	var out comObj
	if hr := vcall(op, 8, uintptr(unsafe.Pointer(&out))); hr != 0 {
		return nil, hrErr("GetResults", hr)
	}
	return out, nil
}

// resultU32: GetResults of an operation whose result is an enum or a boolean.
func resultU32(op comObj) (uint32, error) {
	var out uint32
	if hr := vcall(op, 8, uintptr(unsafe.Pointer(&out))); hr != 0 {
		return 0, hrErr("GetResults", hr)
	}
	return out, nil
}

func hstring(s string) (ole.HString, error) { return ole.NewHString(s) }

// raiseHelloPrompt: the Hello dialog of a desktop app can open behind its window; bring it forward.
func raiseHelloPrompt() {
	go func() {
		cls, _ := syscall.UTF16PtrFromString("Credential Dialog Xaml Host")
		for i := 0; i < 40; i++ {
			time.Sleep(100 * time.Millisecond)
			if h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0); h != 0 {
				procSetForeground.Call(h)
				return
			}
		}
	}()
}

// ---------------- buffers ----------------

func toBuffer(b []byte) (comObj, error) {
	cb, err := factory("Windows.Security.Cryptography.CryptographicBuffer", iidCryptographicBufferStatics)
	if err != nil {
		return nil, err
	}
	defer release(cb)
	var buf comObj
	var p uintptr
	if len(b) > 0 {
		p = uintptr(unsafe.Pointer(&b[0]))
	}
	if hr := vcall(cb, 9, uintptr(uint32(len(b))), p, uintptr(unsafe.Pointer(&buf))); hr != 0 {
		return nil, hrErr("CreateFromByteArray", hr)
	}
	runtime.KeepAlive(b)
	return buf, nil
}

func fromBuffer(buf comObj) ([]byte, error) {
	cb, err := factory("Windows.Security.Cryptography.CryptographicBuffer", iidCryptographicBufferStatics)
	if err != nil {
		return nil, err
	}
	defer release(cb)
	var n uint32
	var data *byte
	if hr := vcall(cb, 10, uintptr(buf), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&data))); hr != 0 {
		return nil, hrErr("CopyToByteArray", hr)
	}
	if data == nil || n == 0 {
		return nil, errors.New("empty signature")
	}
	out := make([]byte, n)
	copy(out, unsafe.Slice(data, n))
	procCoTaskMemFree.Call(uintptr(unsafe.Pointer(data)))
	return out, nil
}

// ---------------- key credentials ----------------

func managerStatics() (comObj, error) {
	return factory("Windows.Security.Credentials.KeyCredentialManager", iidKeyCredentialManagerStatics)
}

func helloSupported() bool {
	ok := false
	_ = onThread(func() error {
		m, err := managerStatics()
		if err != nil {
			return err
		}
		defer release(m)
		var op comObj
		if hr := vcall(m, 6, uintptr(unsafe.Pointer(&op))); hr != 0 {
			return hrErr("IsSupportedAsync", hr)
		}
		defer release(op)
		if err := await(op, 30*time.Second); err != nil {
			return err
		}
		v, err := resultU32(op)
		ok = err == nil && v&0xff != 0
		return err
	})
	return ok
}

// credential opens (create=false) or creates (create=true, prompts) the Argus key credential.
func credential(create bool) (comObj, error) {
	m, err := managerStatics()
	if err != nil {
		return nil, ErrUnavailable
	}
	defer release(m)
	name, err := hstring(credName)
	if err != nil {
		return nil, err
	}
	defer ole.DeleteHString(name)
	var op comObj
	var hr uint32
	if create {
		raiseHelloPrompt()
		hr = vcall(m, 8, uintptr(name), uintptr(optReplaceExisting), uintptr(unsafe.Pointer(&op)))
	} else {
		hr = vcall(m, 9, uintptr(name), uintptr(unsafe.Pointer(&op)))
	}
	if hr != 0 {
		return nil, hrErr("KeyCredentialManager", hr)
	}
	defer release(op)
	if err := await(op, promptWait); err != nil {
		return nil, err
	}
	res, err := resultPtr(op)
	if err != nil {
		return nil, err
	}
	defer release(res)
	var st int32
	if hr := vcall(res, 7, uintptr(unsafe.Pointer(&st))); hr != 0 {
		return nil, hrErr("credential status", hr)
	}
	switch st {
	case kcSuccess:
	case kcNotFound:
		return nil, ErrInvalidated
	case kcUserCanceled, kcUserPrefersPass:
		return nil, ErrCancelled
	case kcSecurityDevLocked:
		return nil, errors.New("Windows Hello is locked for now. Try again in a little while.")
	default:
		return nil, fmt.Errorf("Windows Hello couldn't open its key (status %d)", st)
	}
	var cred comObj
	if hr := vcall(res, 6, uintptr(unsafe.Pointer(&cred))); hr != 0 || cred == nil {
		return nil, hrErr("credential", hr)
	}
	return cred, nil
}

// sign asks Hello to sign data with the credential (one prompt).
func sign(cred comObj, data []byte) ([]byte, error) {
	buf, err := toBuffer(data)
	if err != nil {
		return nil, err
	}
	defer release(buf)
	var op comObj
	raiseHelloPrompt()
	if hr := vcall(cred, 9, uintptr(buf), uintptr(unsafe.Pointer(&op))); hr != 0 {
		return nil, hrErr("RequestSignAsync", hr)
	}
	defer release(op)
	if err := await(op, promptWait); err != nil {
		return nil, err
	}
	res, err := resultPtr(op)
	if err != nil {
		return nil, err
	}
	defer release(res)
	var st int32
	if hr := vcall(res, 7, uintptr(unsafe.Pointer(&st))); hr != 0 {
		return nil, hrErr("sign status", hr)
	}
	switch st {
	case kcSuccess:
	case kcNotFound:
		return nil, ErrInvalidated
	case kcUserCanceled, kcUserPrefersPass:
		return nil, ErrCancelled
	default:
		return nil, fmt.Errorf("Windows Hello couldn't sign (status %d)", st)
	}
	var out comObj
	if hr := vcall(res, 6, uintptr(unsafe.Pointer(&out))); hr != 0 || out == nil {
		return nil, hrErr("signature", hr)
	}
	defer release(out)
	return fromBuffer(out)
}

func deleteCredential() error {
	return onThread(func() error {
		m, err := managerStatics()
		if err != nil {
			return err
		}
		defer release(m)
		name, err := hstring(credName)
		if err != nil {
			return err
		}
		defer ole.DeleteHString(name)
		var op comObj
		if hr := vcall(m, 10, uintptr(name), uintptr(unsafe.Pointer(&op))); hr != 0 {
			return hrErr("DeleteAsync", hr)
		}
		defer release(op)
		return await(op, 30*time.Second)
	})
}

// ---------------- user consent ----------------

func consentStatics() (comObj, error) {
	return factory("Windows.Security.Credentials.UI.UserConsentVerifier", iidUserConsentVerifierStatics)
}

func consentAvailable() (bool, uint32) {
	var avail uint32 = 1
	err := onThread(func() error {
		s, err := consentStatics()
		if err != nil {
			return err
		}
		defer release(s)
		var op comObj
		if hr := vcall(s, 6, uintptr(unsafe.Pointer(&op))); hr != 0 {
			return hrErr("CheckAvailabilityAsync", hr)
		}
		defer release(op)
		if err := await(op, 30*time.Second); err != nil {
			return err
		}
		avail, err = resultU32(op)
		return err
	})
	return err == nil && avail == ucAvailable, avail
}

// ---------------- Vault ----------------

// Status is cached for a minute: the UI asks often and the check is an async WinRT round trip.
func (v *helloVault) Status() Status {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.at.IsZero() && time.Since(v.at) < time.Minute {
		return v.st
	}
	v.st, v.at = v.status(), time.Now()
	return v.st
}

func (v *helloVault) status() Status {
	ok, why := consentAvailable()
	st := Status{Kind: KindHello, Label: "Windows Hello"}
	if !ok {
		switch why {
		case 1:
			st.Reason = "This PC has no Windows Hello fingerprint reader, camera or PIN."
		case 2:
			st.Reason = "Set up Windows Hello in Windows Settings › Accounts › Sign-in options first."
		case 3:
			st.Reason = "Windows Hello is turned off by your organisation."
		default:
			st.Reason = "Windows Hello isn't available right now."
		}
		return st
	}
	st.Available = true
	return st
}

func (v *helloVault) Seal(secret []byte, reason string) error {
	if !helloSupported() {
		return ErrNotKeyBound
	}
	var blob string
	err := onThread(func() error {
		old, _ := v.store.Get(blobKey)
		cred, err := credential(false)
		fresh := false
		if errors.Is(err, ErrInvalidated) { // no key yet: create it (prompts)
			cred, err = credential(true)
			fresh = true
		}
		if err != nil {
			return err
		}
		defer release(cred)
		challenge := NewChallenge()
		if !fresh && old != "" {
			if c, e := BlobChallenge(old); e == nil {
				challenge = c
			}
		}
		sig, err := sign(cred, challenge)
		if err != nil {
			return err
		}
		if !fresh && old != "" && SameKey(old, sig) {
			// same key and challenge as before: the signature is known to be repeatable
		} else {
			// first seal with this key: sign once more to be sure the signature repeats
			again, err := sign(cred, challenge)
			if err != nil {
				return err
			}
			if string(again) != string(sig) {
				return ErrNotKeyBound
			}
		}
		blob, err = SealWithSignature(sig, challenge, secret)
		return err
	})
	if err != nil {
		return err
	}
	return v.store.Set(blobKey, blob)
}

func (v *helloVault) Open(reason string) ([]byte, error) {
	blob, err := v.store.Get(blobKey)
	if err != nil || blob == "" {
		return nil, ErrInvalidated
	}
	challenge, err := BlobChallenge(blob)
	if err != nil {
		return nil, err
	}
	var out []byte
	err = onThread(func() error {
		cred, err := credential(false)
		if err != nil {
			return err
		}
		defer release(cred)
		sig, err := sign(cred, challenge)
		if err != nil {
			return err
		}
		out, err = OpenWithSignature(blob, sig)
		return err
	})
	return out, err
}

func (v *helloVault) Verify(reason string) error {
	return onThread(func() error {
		inter, err := factory("Windows.Security.Credentials.UI.UserConsentVerifier", iidUserConsentVerifierInterop)
		if err != nil {
			return ErrUnavailable
		}
		defer release(inter)
		msg, err := hstring(reason)
		if err != nil {
			return err
		}
		defer ole.DeleteHString(msg)
		hwnd, _, _ := procGetForeground.Call()
		var op comObj
		if hr := vcall(inter, 6, hwnd, uintptr(msg), uintptr(unsafe.Pointer(iidAsyncOpConsentResult)), uintptr(unsafe.Pointer(&op))); hr != 0 {
			return hrErr("RequestVerificationForWindowAsync", hr)
		}
		defer release(op)
		if err := await(op, promptWait); err != nil {
			return err
		}
		r, err := resultU32(op)
		if err != nil {
			return err
		}
		switch r {
		case ucVerified:
			return nil
		case ucCanceled:
			return ErrCancelled
		}
		return fmt.Errorf("Windows Hello didn't confirm it's you (result %d)", r)
	})
}

func (v *helloVault) Sealed() bool {
	b, err := v.store.Get(blobKey)
	return err == nil && b != ""
}

func (v *helloVault) Forget() error {
	_ = v.store.Delete(blobKey)
	_ = deleteCredential()
	return nil
}
