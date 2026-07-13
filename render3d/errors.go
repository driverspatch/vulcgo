// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// errors.go - ошибки 3D-рендерера

package render3d

import "github.com/org-fe/vulcgo/verr"

var errBadVerts = verr.New(verr.CodeInvalid, "render3d: vertices length not multiple of vertex stride")
