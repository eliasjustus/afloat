package com

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Object is one of Windows' own. Its first field leads to its functions, in
// the order of its interface; the first three are the same for all.
type Object struct{ calls *[64]uintptr }

// Error is Windows' number for what went wrong.
type Error uint32

func (e Error) Error() string {
	return fmt.Sprintf("Windows says %#08x (%s)", uint32(e), syscall.Errno(e).Error())
}

func check(r uintptr) error {
	if int32(r) < 0 {
		return Error(r)
	}
	return nil
}

// Call calls its nth function. What args point to has to be alive until then.
//
//go:uintptrescapes
func (o *Object) Call(n int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.calls[n], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return check(r)
}

// Release lets it go. There may be none.
func (o *Object) Release() {
	if o != nil {
		syscall.SyscallN(o.calls[2], uintptr(unsafe.Pointer(o)))
	}
}

// As is the same object seen as another interface.
func (o *Object) As(what *windows.GUID) (*Object, error) {
	var it *Object
	err := o.Call(0, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&it)))
	return it, err
}

var (
	ole32          = windows.NewLazySystemDLL("ole32.dll")
	coIncrement    = ole32.NewProc("CoIncrementMTAUsage")
	coCreate       = ole32.NewProc("CoCreateInstance")
	combase        = windows.NewLazySystemDLL("combase.dll")
	roFactory      = combase.NewProc("RoGetActivationFactory")
	roActivate     = combase.NewProc("RoActivateInstance")
	stringOf       = combase.NewProc("WindowsCreateString")
	stringGone     = combase.NewProc("WindowsDeleteString")
	forEveryThread = sync.OnceValue(func() error {
		var cookie uintptr
		r, _, _ := coIncrement.Call(uintptr(unsafe.Pointer(&cookie)))
		return check(r)
	})
)

// Ready lets every thread call objects, without a word of its own.
func Ready() error { return forEveryThread() }

// Create makes an object of a class.
func Create(class, what *windows.GUID) (*Object, error) {
	var it *Object
	r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(class)), 0, windows.CLSCTX_INPROC_SERVER, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&it)))
	return it, check(r)
}

// String is text as Windows' newer objects take it, until gone is called.
func String(text string) (s uintptr, gone func()) {
	u := windows.StringToUTF16(text)
	stringOf.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&s)))
	return s, func() { stringGone.Call(s) }
}

// Factory is what makes objects of a class by that name.
func Factory(class string, what *windows.GUID) (*Object, error) {
	name, gone := String(class)
	defer gone()
	var it *Object
	r, _, _ := roFactory.Call(name, uintptr(unsafe.Pointer(what)), uintptr(unsafe.Pointer(&it)))
	return it, check(r)
}

// Activate makes an object of a class by that name.
func Activate(class string) (*Object, error) {
	name, gone := String(class)
	defer gone()
	var it *Object
	r, _, _ := roActivate.Call(name, uintptr(unsafe.Pointer(&it)))
	return it, check(r)
}

// GUID is a number like {99fa3ff4-1742-42a6-902e-087d41f965ec}.
func GUID(text string) *windows.GUID {
	g, err := windows.GUIDFromString(text)
	if err != nil {
		panic(err)
	}
	return &g
}
