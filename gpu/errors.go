// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// errors.go - ошибки ядра

package gpu

import "github.com/org-fe/vulcgo/verr"

// Code повторяет GPU_ERR_* из core.h
type Code = verr.Code

const (
	CodeOK        = verr.CodeOK
	CodeInit      = verr.CodeInit
	CodeWindow    = verr.CodeWindow
	CodeInstance  = verr.CodeInstance
	CodeSurface   = verr.CodeSurface
	CodeDevice    = verr.CodeDevice
	CodeAllocator = verr.CodeAllocator
	CodeSwapchain = verr.CodeSwapchain
	CodeResource  = verr.CodeResource
	CodeShader    = verr.CodeShader
	CodePipeline  = verr.CodePipeline
	CodeSubmit    = verr.CodeSubmit
	CodeLimit     = verr.CodeLimit
)

// Error ошибка ядра. алиас verr.Error
type Error = verr.Error

// IsCode проверяет код ошибки, пробиваясь сквозь обёртки
func IsCode(err error, code Code) bool { return verr.IsCode(err, code) }

// errFromCode строит *Error из кода ядра (0 = nil)
func errFromCode(c Code, msg string) error {
	if c == CodeOK {
		return nil
	}
	return verr.New(c, msg)
}
