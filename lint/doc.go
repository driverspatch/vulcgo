// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)

// package lint - статический анализатор vulcgo на базе go/analysis
// проверяет закрытие устройств и завершение кадров
//
// Как отдельный бинарь:
//
//	go install github.com/org-fe/vulcgo/lint/cmd/vulcgo-lint@latest
//	vulcgo-lint ./..
//
// Как часть своего multichecker - импортируй lint.Analyzer
package lint
