//go:build darwin && cgo

package biolock

// Touch ID through LocalAuthentication and the Security framework (cgo, macOS 10.15+).
//
// Seal stores the token as a generic-password item in the data-protection keychain with the
// access control kSecAccessControlBiometryCurrentSet: macOS releases it only after Touch ID, and
// adding or removing a fingerprint makes it unreadable (Open reports ErrInvalidated). That
// keychain needs the keychain-access-groups entitlement on a signed app; an unsigned or ad-hoc
// build gets errSecMissingEntitlement, which is ErrNotKeyBound (presence check only, see biolock.go).

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=10.15
#cgo LDFLAGS: -framework Foundation -framework LocalAuthentication -framework Security
#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <Security/Security.h>
#include <stdlib.h>
#include <string.h>

// 1 = Touch ID ready; otherwise the (negative) LAError code.
static int argus_bio_status(void) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		NSError *e = nil;
		if (![c canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics error:&e]) {
			return e ? (int)e.code : -1;
		}
		return 1;
	}
}

// 0 = confirmed; otherwise the LAError code (-2 user cancel, -4 system cancel, -9 app cancel).
static int argus_bio_verify(const char *reason) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		__block int rc = -1;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		[c evaluatePolicy:LAPolicyDeviceOwnerAuthentication
		  localizedReason:[NSString stringWithUTF8String:reason]
		            reply:^(BOOL ok, NSError *e) {
			rc = ok ? 0 : (e ? (int)e.code : -1);
			dispatch_semaphore_signal(done);
		}];
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
		return rc;
	}
}

static NSDictionary *argus_bio_query(const char *svc, const char *acct) {
	return @{
		(__bridge id)kSecClass: (__bridge id)kSecClassGenericPassword,
		(__bridge id)kSecAttrService: [NSString stringWithUTF8String:svc],
		(__bridge id)kSecAttrAccount: [NSString stringWithUTF8String:acct],
		(__bridge id)kSecUseDataProtectionKeychain: @YES,
	};
}

static int argus_bio_seal(const char *svc, const char *acct, const void *data, int len) {
	@autoreleasepool {
		NSMutableDictionary *q = [argus_bio_query(svc, acct) mutableCopy];
		SecItemDelete((__bridge CFDictionaryRef)q);
		CFErrorRef err = NULL;
		SecAccessControlRef ac = SecAccessControlCreateWithFlags(NULL, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly,
			kSecAccessControlBiometryCurrentSet, &err);
		if (ac == NULL) {
			if (err != NULL) CFRelease(err);
			return -1;
		}
		q[(__bridge id)kSecAttrAccessControl] = (__bridge id)ac;
		q[(__bridge id)kSecValueData] = [NSData dataWithBytes:data length:(NSUInteger)len];
		OSStatus st = SecItemAdd((__bridge CFDictionaryRef)q, NULL);
		CFRelease(ac);
		return (int)st;
	}
}

static int argus_bio_open(const char *svc, const char *acct, const char *reason, void **out, int *outlen) {
	@autoreleasepool {
		*out = NULL;
		*outlen = 0;
		LAContext *c = [[LAContext alloc] init];
		c.localizedReason = [NSString stringWithUTF8String:reason];
		NSMutableDictionary *q = [argus_bio_query(svc, acct) mutableCopy];
		q[(__bridge id)kSecReturnData] = @YES;
		q[(__bridge id)kSecMatchLimit] = (__bridge id)kSecMatchLimitOne;
		q[(__bridge id)kSecUseAuthenticationContext] = c;
		CFTypeRef r = NULL;
		OSStatus st = SecItemCopyMatching((__bridge CFDictionaryRef)q, &r);
		if (st == errSecSuccess && r != NULL) {
			NSData *d = (__bridge_transfer NSData *)r;
			*outlen = (int)d.length;
			*out = malloc(d.length > 0 ? d.length : 1);
			memcpy(*out, d.bytes, d.length);
		}
		return (int)st;
	}
}

// errSecSuccess or errSecInteractionNotAllowed: the item exists (reading it would prompt).
static int argus_bio_exists(const char *svc, const char *acct) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		c.interactionNotAllowed = YES;
		NSMutableDictionary *q = [argus_bio_query(svc, acct) mutableCopy];
		q[(__bridge id)kSecReturnAttributes] = @YES;
		q[(__bridge id)kSecMatchLimit] = (__bridge id)kSecMatchLimitOne;
		q[(__bridge id)kSecUseAuthenticationContext] = c;
		CFTypeRef r = NULL;
		OSStatus st = SecItemCopyMatching((__bridge CFDictionaryRef)q, &r);
		if (r != NULL) CFRelease(r);
		return (int)st;
	}
}

static int argus_bio_delete(const char *svc, const char *acct) {
	@autoreleasepool {
		return (int)SecItemDelete((__bridge CFDictionaryRef)argus_bio_query(svc, acct));
	}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

const (
	macService = "argus-desktop.biolock"
	macAccount = "session"

	errSecSuccess             = 0
	errSecUserCanceled        = -128
	errSecAuthFailed          = -25293
	errSecItemNotFound        = -25300
	errSecInteractionNotAllow = -25308
	errSecMissingEntitlement  = -34018

	laUserCancel       = -2
	laSystemCancel     = -4
	laAppCancel        = -9
	laBiometryNotAvail = -6
	laBiometryNotEnrol = -7
	laPasscodeNotSet   = -5
)

type touchVault struct{}

func newVault(Store) Vault { return touchVault{} }

func cstr(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
}

func (touchVault) Status() Status {
	st := Status{Kind: KindTouchID, Label: "Touch ID"}
	switch rc := int(C.argus_bio_status()); rc {
	case 1:
		st.Available = true
	case laBiometryNotEnrol:
		st.Reason = "Add a fingerprint in System Settings › Touch ID & Password first."
	case laPasscodeNotSet:
		st.Reason = "Set a login password on this Mac first."
	case laBiometryNotAvail:
		st.Reason = "This Mac has no Touch ID."
	default:
		st.Reason = "Touch ID isn't available right now."
	}
	return st
}

func (touchVault) Seal(secret []byte, reason string) error {
	svc, f1 := cstr(macService)
	defer f1()
	acct, f2 := cstr(macAccount)
	defer f2()
	var p unsafe.Pointer
	if len(secret) > 0 {
		p = C.CBytes(secret)
		defer C.free(p)
	}
	switch rc := int(C.argus_bio_seal(svc, acct, p, C.int(len(secret)))); rc {
	case errSecSuccess:
		return nil
	case errSecMissingEntitlement:
		return ErrNotKeyBound
	default:
		return fmt.Errorf("Touch ID couldn't save your sign-in (OSStatus %d)", rc)
	}
}

func (touchVault) Open(reason string) ([]byte, error) {
	svc, f1 := cstr(macService)
	defer f1()
	acct, f2 := cstr(macAccount)
	defer f2()
	why, f3 := cstr(reason)
	defer f3()
	var out unsafe.Pointer
	var n C.int
	rc := int(C.argus_bio_open(svc, acct, why, &out, &n))
	if out != nil {
		defer C.free(out)
	}
	switch rc {
	case errSecSuccess:
		return C.GoBytes(out, n), nil
	case errSecUserCanceled:
		return nil, ErrCancelled
	case errSecItemNotFound:
		return nil, ErrInvalidated // fingerprints changed (BiometryCurrentSet) or the item is gone
	case errSecAuthFailed:
		return nil, errors.New("Touch ID didn't recognise you. Try again.")
	}
	return nil, fmt.Errorf("Touch ID couldn't open your sign-in (OSStatus %d)", rc)
}

func (touchVault) Verify(reason string) error {
	why, f := cstr(reason)
	defer f()
	switch rc := int(C.argus_bio_verify(why)); rc {
	case 0:
		return nil
	case laUserCancel, laSystemCancel, laAppCancel:
		return ErrCancelled
	default:
		return fmt.Errorf("Touch ID didn't confirm it's you (LAError %d)", rc)
	}
}

func (touchVault) Sealed() bool {
	svc, f1 := cstr(macService)
	defer f1()
	acct, f2 := cstr(macAccount)
	defer f2()
	rc := int(C.argus_bio_exists(svc, acct))
	return rc == errSecSuccess || rc == errSecInteractionNotAllow
}

func (touchVault) Forget() error {
	svc, f1 := cstr(macService)
	defer f1()
	acct, f2 := cstr(macAccount)
	defer f2()
	C.argus_bio_delete(svc, acct)
	return nil
}
