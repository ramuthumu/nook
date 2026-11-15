// Package keychain stores service credentials in the macOS login Keychain.
package keychain

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>
static CFMutableDictionaryRef query(const char *name) {
    CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    CFStringRef account = CFStringCreateWithCString(NULL, name, kCFStringEncodingUTF8);
    CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
    CFDictionarySetValue(q, kSecAttrService, CFSTR("dev.nook.services"));
    CFDictionarySetValue(q, kSecAttrAccount, account);
    CFRelease(account);
    return q;
}
static OSStatus put(const char *name, const char *value) {
    CFMutableDictionaryRef q = query(name);
    CFDataRef data = CFDataCreate(NULL, (const UInt8 *)value, strlen(value));
    CFMutableDictionaryRef attrs = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    CFDictionarySetValue(attrs, kSecValueData, data);
    OSStatus s = SecItemUpdate(q, attrs);
    if (s == errSecItemNotFound) {
        CFDictionarySetValue(q, kSecValueData, data);
        s = SecItemAdd(q, NULL);
    }
    CFRelease(attrs); CFRelease(data); CFRelease(q);
    return s;
}
static OSStatus get(const char *name, UInt32 *size, void **value) {
    CFMutableDictionaryRef q = query(name);
    CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
    CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
    CFTypeRef result = NULL;
    OSStatus s = SecItemCopyMatching(q, &result);
    CFRelease(q);
    if (s != errSecSuccess) return s;
    *size = (UInt32)CFDataGetLength((CFDataRef)result);
    *value = malloc(*size + 1);
    if (*value == NULL) { CFRelease(result); return errSecAllocate; }
    memcpy(*value, CFDataGetBytePtr((CFDataRef)result), *size);
    CFRelease(result);
    return errSecSuccess;
}
static OSStatus del(const char *name) {
    CFMutableDictionaryRef q = query(name);
    OSStatus s = SecItemDelete(q); CFRelease(q);
    return s == errSecItemNotFound ? errSecSuccess : s;
}
*/
import "C"
import (
	"fmt"
	"strings"
	"unsafe"
)

type Store struct{}

func status(s C.OSStatus) error {
	if s != 0 {
		return fmt.Errorf("macOS Keychain returned status %d", int(s))
	}
	return nil
}
func (Store) Put(name, value string) error {
	if strings.ContainsRune(value, 0) {
		return fmt.Errorf("credential contains a NUL byte")
	}
	n, v := C.CString(name), C.CString(value)
	defer C.free(unsafe.Pointer(n))
	defer C.free(unsafe.Pointer(v))
	return status(C.put(n, v))
}
func (Store) Get(name string) (string, error) {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	var size C.UInt32
	var value unsafe.Pointer
	if err := status(C.get(n, &size, &value)); err != nil {
		return "", err
	}
	defer C.free(value)
	return C.GoStringN((*C.char)(value), C.int(size)), nil
}
func (Store) Delete(name string) error {
	n := C.CString(name)
	defer C.free(unsafe.Pointer(n))
	return status(C.del(n))
}
