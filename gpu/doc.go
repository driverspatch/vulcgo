// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// package gpu - низкоуровневый Vulkan API для Go
//
// ядро скрывает instance, device, swapchain, синхронизацию и компиляцию шейдеров
// encoder собирает команды в []byte, gpu_submit отправляет их одним вызовом
//
// минимальный цикл кадра
//
//	dev, err := gpu.New(gpu.Config{Width: 800, Height: 600, Title: "app"})
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer dev.Close()
//
//	for !dev.ShouldClose() {
//		dev.Poll()
//		f, err := dev.Begin()
//		if err != nil {
//			log.Fatal(err)
//		// команды кадра через f.Encoder()
//		if err := f.End(); err != nil {
//			log.Fatal(err)
//		}
//	}
//
// для нескольких pass и compute используй dev.BeginEx(false)
//
// ввод: dev.KeyDown, dev.MousePos, dev.MouseDown
// лимиты: dev.GetLimits
package gpu
