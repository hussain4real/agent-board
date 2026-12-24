//go:build darwin && cgo

package setup

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static OSStatus boardCredential(int op, const char *name, const char *value, char **out) {
    CFMutableDictionaryRef query=CFDictionaryCreateMutable(NULL,0,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
    CFStringRef account=CFStringCreateWithCString(NULL,name,kCFStringEncodingUTF8);
    if (!account) {CFRelease(query);return errSecParam;}
    CFDictionarySetValue(query,kSecClass,kSecClassGenericPassword);
    CFDictionarySetValue(query,kSecAttrService,CFSTR("agent-board.local"));
    CFDictionarySetValue(query,kSecAttrAccount,account);
    CFRelease(account);
    OSStatus status;
    if (op==0) {
        CFDictionarySetValue(query,kSecReturnData,kCFBooleanTrue);
        CFDataRef bytes=NULL;
        status=SecItemCopyMatching(query,(CFTypeRef*)&bytes);
        if (status==errSecSuccess && bytes) {
            *out=strndup((const char*)CFDataGetBytePtr(bytes),CFDataGetLength(bytes));
            CFRelease(bytes);
        }
    } else if (op==1) {
        CFDataRef data=CFDataCreate(NULL,(const UInt8*)value,strlen(value));
        CFMutableDictionaryRef changes=CFDictionaryCreateMutable(NULL,0,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
        CFDictionarySetValue(changes,kSecValueData,data);
        status=SecItemUpdate(query,changes);
        if(status==errSecItemNotFound) {
            CFDictionarySetValue(query,kSecValueData,data);
            CFDictionarySetValue(query,kSecAttrAccessible,kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly);
            status=SecItemAdd(query,NULL);
        }
        CFRelease(changes);
        CFRelease(data);
    } else {
        status=SecItemDelete(query);
    }
    CFRelease(query);
    return status;
}
*/
import "C"
import (
	"context"
	"unsafe"
)

func keychain(op int, name, value string) (string, error) {
	n, v := C.CString(name), C.CString(value)
	defer C.free(unsafe.Pointer(n))
	defer C.free(unsafe.Pointer(v))
	var out *C.char
	status := C.boardCredential(C.int(op), n, v, &out)
	if status == C.errSecItemNotFound {
		if op == 2 {
			return "", nil
		}
		return "", ErrMissing
	}
	if status != C.errSecSuccess {
		return "", ErrVault
	}
	if out != nil {
		defer C.free(unsafe.Pointer(out))
		return C.GoString(out), nil
	}
	return "", nil
}
func (SystemVault) Read(_ context.Context, name string) (string, error) { return keychain(0, name, "") }
func (SystemVault) Store(_ context.Context, name, value string) error {
	_, err := keychain(1, name, value)
	return err
}
func (SystemVault) Remove(_ context.Context, name string) error {
	_, err := keychain(2, name, "")
	return err
}
