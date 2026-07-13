// SPDX-License-Identifier: MIT
//
// verr - единый тип ошибок vulcgo
// пакеты возвращают его напрямую или через Wrap

package verr

import (
	"errors"
	"fmt"
)

// Code категория ошибки
// коды ядра зеркалят GPU_ERR_* из core.h
type Code int

const (
	CodeOK Code = 0

	// ядро / Vulkan
	CodeInit      Code = -1
	CodeWindow    Code = -2
	CodeInstance  Code = -3
	CodeSurface   Code = -4
	CodeDevice    Code = -5
	CodeAllocator Code = -6
	CodeSwapchain Code = -7
	CodeResource  Code = -8
	CodeShader    Code = -9
	CodePipeline  Code = -10
	CodeSubmit    Code = -11
	CodeLimit     Code = -12

	// общие
	CodeInvalid     Code = -100
	CodeNotFound    Code = -101
	CodeParse       Code = -102
	CodeUnsupported Code = -103
	CodeIO          Code = -104
)

func (c Code) String() string {
	switch c {
	case CodeOK:
		return "ok"
	case CodeInit:
		return "init"
	case CodeWindow:
		return "window"
	case CodeInstance:
		return "instance"
	case CodeSurface:
		return "surface"
	case CodeDevice:
		return "device"
	case CodeAllocator:
		return "allocator"
	case CodeSwapchain:
		return "swapchain"
	case CodeResource:
		return "resource"
	case CodeShader:
		return "shader"
	case CodePipeline:
		return "pipeline"
	case CodeSubmit:
		return "submit"
	case CodeLimit:
		return "limit"
	case CodeInvalid:
		return "invalid argument"
	case CodeNotFound:
		return "not found"
	case CodeParse:
		return "parse"
	case CodeUnsupported:
		return "unsupported"
	case CodeIO:
		return "io"
	default:
		return fmt.Sprintf("code(%d)", int(c))
	}
}

// Error типизированная ошибка с кодом, сообщением и причиной
type Error struct {
	Code  Code
	Msg   string
	Cause error
}

func (e *Error) Error() string {
	prefix := "vulcgo: " + e.Code.String()
	if e.Msg == "" {
		if e.Cause != nil {
			return prefix + ": " + e.Cause.Error()
		}
		return prefix
	}
	if e.Cause != nil {
		return prefix + ": " + e.Msg + ": " + e.Cause.Error()
	}
	return prefix + ": " + e.Msg
}

// Unwrap возвращает причину ошибки
func (e *Error) Unwrap() error { return e.Cause }

// Is сравнивает ошибки по коду
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	return e.Code == t.Code
}

// New создаёт ошибку с кодом и сообщением
func New(code Code, msg string) *Error {
	return &Error{Code: code, Msg: msg}
}

// Wrap оборачивает существующую ошибку в код (сохраняет Cause для Unwrap)
func Wrap(code Code, msg string, cause error) *Error {
	if cause == nil {
		return New(code, msg)
	}
	return &Error{Code: code, Msg: msg, Cause: cause}
}

// From возвращает nil для nil-ошибки, иначе Wrap с данным кодом
func From(code Code, msg string, err error) error {
	if err == nil {
		return nil
	}
	return Wrap(code, msg, err)
}

// IsCode проверяет, что err (возможно обёрнутая) имеет заданный код
func IsCode(err error, code Code) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}

// Newf создаёт ошибку с форматированным сообщением
func Newf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Wrapf оборачивает cause в код с форматированным сообщением
func Wrapf(code Code, cause error, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...), Cause: cause}
}
