/*
 * SPDX-License-Identifier: MIT
 *
 * vulcgo - Vulkan rendering library for Go.
 *
 * Project:  vulcgo
 * Homepage: https://project-fe.dev
 * Author:   c0redev <https://unitdev.run>
 * License:  MIT (see LICENSE)
 *
 * core.cpp - реализация GPU-ядра. Содержит единственную TU с VMA и
 * stb_image. Вся тяжёлая работа Vulkan живёт здесь; Go общается только
 * через плоский C API из core.h.
 */
#define GLFW_INCLUDE_VULKAN
#include <GLFW/glfw3.h>

#define VMA_IMPLEMENTATION
#include "vk_mem_alloc.h"

#define STB_IMAGE_IMPLEMENTATION
#include "stb_image.h"

#include <shaderc/shaderc.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

#include "core.h"
#include "cmd.h"

#define MAX_FRAMES 2
#define MAX_IMAGES 8

namespace {

struct Buffer {
	VkBuffer buf;
	VmaAllocation alloc;
	VmaAllocationInfo info;
	uint64_t size;
	int usage;
	int mem;
	int alive;
};

struct Texture {
	VkImage img;
	VmaAllocation alloc;
	VkImageView view;
	uint32_t w, h, mips;
	VkFormat fmt;
	VkImageLayout layout;
	int is_depth;
	int alive;
};

struct Sampler {
	VkSampler handle;
	int alive;
};

struct Shader {
	VkShaderModule mod;
	int stage;
	int alive;
};

struct Pipeline {
	VkPipeline handle;
	VkPipelineLayout layout;
	VkDescriptorSetLayout set_layout;
	int compute;
	uint32_t storage_bindings;
	uint32_t push_size;
	int alive;
};

struct RenderTarget {
	VkImage color_img;
	VmaAllocation color_alloc;
	VkImageView color_view;
	VkImage depth_img;
	VmaAllocation depth_alloc;
	VkImageView depth_view;
	VkRenderPass pass;
	VkFramebuffer fb;
	VkFormat color_fmt;
	VkFormat depth_fmt;
	uint32_t w, h;
	int alive;
};

} // namespace

struct gpu_device {
	GLFWwindow *win;
	VkInstance inst;
	VkDebugUtilsMessengerEXT dbg;
	VkSurfaceKHR surf;
	VkPhysicalDevice phys;
	VkPhysicalDeviceProperties props;
	VkDevice dev;
	VmaAllocator vma;
	uint32_t gfx_family;
	uint32_t present_family;
	VkQueue gfx_queue;
	VkQueue present_queue;
	VkSampleCountFlagBits samples;

	VkSwapchainKHR swap;
	VkFormat fmt;
	VkColorSpaceKHR color_space;
	VkPresentModeKHR present_mode;
	VkExtent2D extent;
	uint32_t img_count;
	VkImage images[MAX_IMAGES];
	VkImageView views[MAX_IMAGES];
	VkFramebuffer fbs[MAX_IMAGES];

	/* depth + msaa color target */
	int has_depth;
	VkFormat depth_fmt;
	VkImage depth_img;
	VmaAllocation depth_alloc;
	VkImageView depth_view;
	VkImage msaa_img;
	VmaAllocation msaa_alloc;
	VkImageView msaa_view;

	VkRenderPass pass;
	VkCommandPool pool;
	VkCommandBuffer cmd[MAX_FRAMES];
	VkSemaphore avail[MAX_FRAMES];
	VkSemaphore done[MAX_IMAGES];
	VkFence in_flight[MAX_FRAMES];
	uint32_t frame;
	uint32_t cur_image;

	/* descriptor pool для bindless-ish апдейтов на кадр */
	VkDescriptorPool desc_pool;
	VkDescriptorSetLayout set_layout;

	/* dummy ресурсы для незаданных биндингов */
	gpu_texture dummy_tex;
	gpu_sampler dummy_sampler;
	gpu_buffer dummy_ubo;
	gpu_buffer dummy_ssbo; /* dummy storage для unbound compute */

	shaderc_compiler_t shaderc;

	std::vector<Buffer> buffers;
	std::vector<Texture> textures;
	std::vector<Sampler> samplers;
	std::vector<Shader> shaders;
	std::vector<Pipeline> pipelines;
	std::vector<RenderTarget> targets;

	float clear[4];
	float clear_depth;
	int vsync;

	/* состояние ввода */
	int keys[512];
	double mouse_x, mouse_y;
	int mouse_btn[8];
	double wheel;
	int input_ready;
	int want_msaa;
	int resize_pending;
	char err[512];

	/* состояние executor-а между вызовами gpu_submit в пределах кадра */
	gpu_pipeline cur_pipeline;
	VkPipelineLayout cur_layout;
	uint32_t cur_push;
	gpu_buffer uni_buf;
	uint64_t uni_off;
	uint64_t uni_size;
	gpu_texture tex_bind[8];
	gpu_sampler smp_bind[8];
	gpu_buffer sto_buf[8];
	uint64_t sto_off[8];
	uint64_t sto_size[8];
	gpu_buffer joint_buf; /* storage суставов для skinning (binding 9) */
	int in_renderpass;
	int cs_dirty; /* storage-буферы записаны compute, нужен barrier перед graphics */
	int frame_did_render; /* кадр начал graphics render pass (для present) */
};

static void
set_err(gpu_device *d, const char *msg)
{
	if (d)
		snprintf(d->err, sizeof(d->err), "%s", msg);
}

static VkFormat
to_vk_format(int f)
{
	switch (f) {
	case GPU_FMT_RGBA8_UNORM: return VK_FORMAT_R8G8B8A8_UNORM;
	case GPU_FMT_RGBA8_SRGB:  return VK_FORMAT_R8G8B8A8_SRGB;
	case GPU_FMT_BGRA8_SRGB:  return VK_FORMAT_B8G8R8A8_SRGB;
	case GPU_FMT_R8_UNORM:    return VK_FORMAT_R8_UNORM;
	case GPU_FMT_RGBA16F:     return VK_FORMAT_R16G16B16A16_SFLOAT;
	case GPU_FMT_RGBA32F:     return VK_FORMAT_R32G32B32A32_SFLOAT;
	case GPU_FMT_DEPTH32F:    return VK_FORMAT_D32_SFLOAT;
	case GPU_FMT_DEPTH24_S8:  return VK_FORMAT_D24_UNORM_S8_UINT;
	default:                  return VK_FORMAT_R8G8B8A8_UNORM;
	}
}

/* формат вершинного атрибута: интерпретируем как float-векторы */
static VkFormat
to_vk_attr_format(int f)
{
	switch (f) {
	case 0: return VK_FORMAT_R32_SFLOAT;
	case 1: return VK_FORMAT_R32G32_SFLOAT;
	case 2: return VK_FORMAT_R32G32B32_SFLOAT;
	case 3: return VK_FORMAT_R32G32B32A32_SFLOAT;
	case 4: return VK_FORMAT_R8G8B8A8_UNORM; /* упакованный цвет */
	default: return VK_FORMAT_R32G32B32_SFLOAT;
	}
}

static VkSampleCountFlagBits
to_samples(int n)
{
	switch (n) {
	case 2: return VK_SAMPLE_COUNT_2_BIT;
	case 4: return VK_SAMPLE_COUNT_4_BIT;
	case 8: return VK_SAMPLE_COUNT_8_BIT;
	default: return VK_SAMPLE_COUNT_1_BIT;
	}
}

/* пулы хендлов: индекс+1 как id, 0 невалиден */
template <typename T>
static uint32_t
pool_alloc(std::vector<T> &pool, const T &val)
{
	for (uint32_t i = 0; i < pool.size(); i++) {
		if (!pool[i].alive) {
			pool[i] = val;
			pool[i].alive = 1;
			return i + 1;
		}
	}
	pool.push_back(val);
	pool.back().alive = 1;
	return (uint32_t)pool.size();
}

template <typename T>
static T *
pool_get(std::vector<T> &pool, uint32_t id)
{
	if (id == 0 || id > pool.size())
		return nullptr;
	T *p = &pool[id - 1];
	return p->alive ? p : nullptr;
}

static VKAPI_ATTR VkBool32 VKAPI_CALL
debug_cb(VkDebugUtilsMessageSeverityFlagBitsEXT sev,
         VkDebugUtilsMessageTypeFlagsEXT type,
         const VkDebugUtilsMessengerCallbackDataEXT *data, void *ud)
{
	(void)type;
	(void)ud;
	if (sev >= VK_DEBUG_UTILS_MESSAGE_SEVERITY_WARNING_BIT_EXT)
		fprintf(stderr, "[vulcgo][vk] %s\n", data->pMessage);
	return VK_FALSE;
}

static void auto_name(gpu_device *d, uint32_t type, uint64_t handle,
    const char *kind, uint32_t id);

static void
fb_resize_cb(GLFWwindow *win, int w, int h)
{
	(void)w;
	(void)h;
	gpu_device *d = (gpu_device *)glfwGetWindowUserPointer(win);
	if (d)
		d->resize_pending = 1;
}

static void
key_cb(GLFWwindow *win, int key, int scancode, int action, int mods)
{
	(void)scancode;
	(void)mods;
	gpu_device *d = (gpu_device *)glfwGetWindowUserPointer(win);
	if (!d || key < 0 || key >= 512)
		return;
	if (action == GLFW_PRESS)
		d->keys[key] = 1;
	else if (action == GLFW_RELEASE)
		d->keys[key] = 0;
}

static void
mouse_pos_cb(GLFWwindow *win, double x, double y)
{
	gpu_device *d = (gpu_device *)glfwGetWindowUserPointer(win);
	if (d) {
		d->mouse_x = x;
		d->mouse_y = y;
	}
}

static void
mouse_btn_cb(GLFWwindow *win, int button, int action, int mods)
{
	(void)mods;
	gpu_device *d = (gpu_device *)glfwGetWindowUserPointer(win);
	if (!d || button < 0 || button >= 8)
		return;
	d->mouse_btn[button] = (action == GLFW_PRESS) ? 1 : 0;
}

static void
scroll_cb(GLFWwindow *win, double xoff, double yoff)
{
	(void)xoff;
	gpu_device *d = (gpu_device *)glfwGetWindowUserPointer(win);
	if (d)
		d->wheel += yoff;
}

static int
create_instance(gpu_device *d, int validation)
{
	uint32_t ext_count = 0;
	const char **glfw_ext = glfwGetRequiredInstanceExtensions(&ext_count);
	if (!glfw_ext) {
		set_err(d, "glfw: no required Vulkan extensions (no loader?)");
		return GPU_ERR_INSTANCE;
	}
	std::vector<const char *> exts(glfw_ext, glfw_ext + ext_count);
	if (validation)
		exts.push_back(VK_EXT_DEBUG_UTILS_EXTENSION_NAME);

	VkApplicationInfo app{};
	app.sType = VK_STRUCTURE_TYPE_APPLICATION_INFO;
	app.pApplicationName = "vulcgo";
	app.applicationVersion = VK_MAKE_VERSION(0, 2, 0);
	app.pEngineName = "vulcgo";
	app.engineVersion = VK_MAKE_VERSION(0, 2, 0);
	app.apiVersion = VK_API_VERSION_1_3;

	const char *layers[] = {"VK_LAYER_KHRONOS_validation"};
	VkInstanceCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO;
	ci.pApplicationInfo = &app;
	ci.enabledExtensionCount = (uint32_t)exts.size();
	ci.ppEnabledExtensionNames = exts.data();
	if (validation) {
		ci.enabledLayerCount = 1;
		ci.ppEnabledLayerNames = layers;
	}
	if (vkCreateInstance(&ci, nullptr, &d->inst) != VK_SUCCESS) {
		set_err(d, "vkCreateInstance failed");
		return GPU_ERR_INSTANCE;
	}
	return GPU_OK;
}

static void
setup_debug(gpu_device *d)
{
	auto fn = (PFN_vkCreateDebugUtilsMessengerEXT)vkGetInstanceProcAddr(
	    d->inst, "vkCreateDebugUtilsMessengerEXT");
	if (!fn)
		return;
	VkDebugUtilsMessengerCreateInfoEXT ci{};
	ci.sType = VK_STRUCTURE_TYPE_DEBUG_UTILS_MESSENGER_CREATE_INFO_EXT;
	ci.messageSeverity = VK_DEBUG_UTILS_MESSAGE_SEVERITY_WARNING_BIT_EXT |
	                     VK_DEBUG_UTILS_MESSAGE_SEVERITY_ERROR_BIT_EXT;
	ci.messageType = VK_DEBUG_UTILS_MESSAGE_TYPE_GENERAL_BIT_EXT |
	                 VK_DEBUG_UTILS_MESSAGE_TYPE_VALIDATION_BIT_EXT |
	                 VK_DEBUG_UTILS_MESSAGE_TYPE_PERFORMANCE_BIT_EXT;
	ci.pfnUserCallback = debug_cb;
	fn(d->inst, &ci, nullptr, &d->dbg);
}

static VkSampleCountFlagBits
max_samples(VkPhysicalDevice phys, int want)
{
	VkPhysicalDeviceProperties p;
	vkGetPhysicalDeviceProperties(phys, &p);
	VkSampleCountFlags counts = p.limits.framebufferColorSampleCounts &
	                            p.limits.framebufferDepthSampleCounts;
	VkSampleCountFlagBits w = to_samples(want);
	if (w & counts)
		return w;
	if (counts & VK_SAMPLE_COUNT_4_BIT) return VK_SAMPLE_COUNT_4_BIT;
	if (counts & VK_SAMPLE_COUNT_2_BIT) return VK_SAMPLE_COUNT_2_BIT;
	return VK_SAMPLE_COUNT_1_BIT;
}

static int
pick_device(gpu_device *d)
{
	uint32_t n = 0;
	vkEnumeratePhysicalDevices(d->inst, &n, nullptr);
	if (n == 0) {
		set_err(d, "no Vulkan-capable GPU");
		return GPU_ERR_DEVICE;
	}
	std::vector<VkPhysicalDevice> devs(n);
	vkEnumeratePhysicalDevices(d->inst, &n, devs.data());

	VkPhysicalDevice best = VK_NULL_HANDLE;
	uint32_t best_gfx = 0, best_present = 0;
	int best_score = -1;

	for (auto pd : devs) {
		uint32_t qn = 0;
		vkGetPhysicalDeviceQueueFamilyProperties(pd, &qn, nullptr);
		std::vector<VkQueueFamilyProperties> qs(qn);
		vkGetPhysicalDeviceQueueFamilyProperties(pd, &qn, qs.data());
		int gfx = -1, present = -1;
		for (uint32_t j = 0; j < qn; j++) {
			if (qs[j].queueFlags & VK_QUEUE_GRAPHICS_BIT)
				gfx = (int)j;
			VkBool32 sup = 0;
			vkGetPhysicalDeviceSurfaceSupportKHR(pd, j, d->surf, &sup);
			if (sup)
				present = (int)j;
		}
		if (gfx < 0 || present < 0)
			continue;
		VkPhysicalDeviceProperties props;
		vkGetPhysicalDeviceProperties(pd, &props);
		int score = 0;
		if (props.deviceType == VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU)
			score += 1000;
		score += (int)(props.limits.maxImageDimension2D / 1024);
		if (score > best_score) {
			best_score = score;
			best = pd;
			best_gfx = (uint32_t)gfx;
			best_present = (uint32_t)present;
		}
	}
	if (best == VK_NULL_HANDLE) {
		set_err(d, "no GPU with graphics+present queue");
		return GPU_ERR_DEVICE;
	}
	d->phys = best;
	d->gfx_family = best_gfx;
	d->present_family = best_present;
	vkGetPhysicalDeviceProperties(best, &d->props);
	d->samples = max_samples(best, d->want_msaa);
	return GPU_OK;
}

static int
create_device(gpu_device *d)
{
	float prio = 1.0f;
	VkDeviceQueueCreateInfo qci[2]{};
	uint32_t qcount = 1;
	qci[0].sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO;
	qci[0].queueFamilyIndex = d->gfx_family;
	qci[0].queueCount = 1;
	qci[0].pQueuePriorities = &prio;
	if (d->present_family != d->gfx_family) {
		qci[1].sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO;
		qci[1].queueFamilyIndex = d->present_family;
		qci[1].queueCount = 1;
		qci[1].pQueuePriorities = &prio;
		qcount = 2;
	}
	VkPhysicalDeviceFeatures feats{};
	feats.samplerAnisotropy = VK_TRUE;
	feats.fillModeNonSolid = VK_TRUE;

	const char *ext[] = {VK_KHR_SWAPCHAIN_EXTENSION_NAME};
	VkDeviceCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO;
	ci.queueCreateInfoCount = qcount;
	ci.pQueueCreateInfos = qci;
	ci.enabledExtensionCount = 1;
	ci.ppEnabledExtensionNames = ext;
	ci.pEnabledFeatures = &feats;
	if (vkCreateDevice(d->phys, &ci, nullptr, &d->dev) != VK_SUCCESS) {
		set_err(d, "vkCreateDevice failed");
		return GPU_ERR_DEVICE;
	}
	vkGetDeviceQueue(d->dev, d->gfx_family, 0, &d->gfx_queue);
	vkGetDeviceQueue(d->dev, d->present_family, 0, &d->present_queue);
	return GPU_OK;
}

static int
create_allocator(gpu_device *d)
{
	VmaAllocatorCreateInfo ci{};
	ci.physicalDevice = d->phys;
	ci.device = d->dev;
	ci.instance = d->inst;
	ci.vulkanApiVersion = VK_API_VERSION_1_3;
	if (vmaCreateAllocator(&ci, &d->vma) != VK_SUCCESS) {
		set_err(d, "vmaCreateAllocator failed");
		return GPU_ERR_ALLOCATOR;
	}
	return GPU_OK;
}

/* одноразовый command buffer для загрузок и переходов layout */
static VkCommandBuffer
begin_oneshot(gpu_device *d)
{
	VkCommandBufferAllocateInfo ai{};
	ai.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO;
	ai.commandPool = d->pool;
	ai.level = VK_COMMAND_BUFFER_LEVEL_PRIMARY;
	ai.commandBufferCount = 1;
	VkCommandBuffer cb;
	vkAllocateCommandBuffers(d->dev, &ai, &cb);
	VkCommandBufferBeginInfo bi{};
	bi.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO;
	bi.flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT;
	vkBeginCommandBuffer(cb, &bi);
	return cb;
}

static void
end_oneshot(gpu_device *d, VkCommandBuffer cb)
{
	vkEndCommandBuffer(cb);
	VkSubmitInfo si{};
	si.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO;
	si.commandBufferCount = 1;
	si.pCommandBuffers = &cb;
	vkQueueSubmit(d->gfx_queue, 1, &si, VK_NULL_HANDLE);
	vkQueueWaitIdle(d->gfx_queue);
	vkFreeCommandBuffers(d->dev, d->pool, 1, &cb);
}

static int
create_swapchain(gpu_device *d)
{
	VkSurfaceCapabilitiesKHR caps;
	vkGetPhysicalDeviceSurfaceCapabilitiesKHR(d->phys, d->surf, &caps);

	uint32_t fn = 0;
	vkGetPhysicalDeviceSurfaceFormatsKHR(d->phys, d->surf, &fn, nullptr);
	if (fn == 0) {
		set_err(d, "surface has no formats");
		return GPU_ERR_SWAPCHAIN;
	}
	std::vector<VkSurfaceFormatKHR> fmts(fn);
	vkGetPhysicalDeviceSurfaceFormatsKHR(d->phys, d->surf, &fn, fmts.data());
	VkSurfaceFormatKHR chosen = fmts[0];
	for (auto &f : fmts) {
		if (f.format == VK_FORMAT_B8G8R8A8_SRGB &&
		    f.colorSpace == VK_COLOR_SPACE_SRGB_NONLINEAR_KHR) {
			chosen = f;
			break;
		}
	}
	d->fmt = chosen.format;
	d->color_space = chosen.colorSpace;

	VkPresentModeKHR mode = VK_PRESENT_MODE_FIFO_KHR;
	if (!d->vsync) {
		uint32_t pn = 0;
		vkGetPhysicalDeviceSurfacePresentModesKHR(d->phys, d->surf, &pn, nullptr);
		std::vector<VkPresentModeKHR> modes(pn);
		vkGetPhysicalDeviceSurfacePresentModesKHR(d->phys, d->surf, &pn, modes.data());
		for (auto m : modes)
			if (m == VK_PRESENT_MODE_MAILBOX_KHR)
				mode = m;
	}
	d->present_mode = mode;

	if (caps.currentExtent.width != 0xFFFFFFFF) {
		d->extent = caps.currentExtent;
	} else {
		int w, h;
		glfwGetFramebufferSize(d->win, &w, &h);
		d->extent.width = (uint32_t)w;
		d->extent.height = (uint32_t)h;
	}

	uint32_t want = caps.minImageCount + 1;
	if (caps.maxImageCount > 0 && want > caps.maxImageCount)
		want = caps.maxImageCount;
	if (want > MAX_IMAGES)
		want = MAX_IMAGES;

	VkSwapchainCreateInfoKHR ci{};
	ci.sType = VK_STRUCTURE_TYPE_SWAPCHAIN_CREATE_INFO_KHR;
	ci.surface = d->surf;
	ci.minImageCount = want;
	ci.imageFormat = chosen.format;
	ci.imageColorSpace = chosen.colorSpace;
	ci.imageExtent = d->extent;
	ci.imageArrayLayers = 1;
	ci.imageUsage = VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT;
	ci.preTransform = caps.currentTransform;
	ci.compositeAlpha = VK_COMPOSITE_ALPHA_OPAQUE_BIT_KHR;
	ci.presentMode = mode;
	ci.clipped = VK_TRUE;
	uint32_t fam[2] = {d->gfx_family, d->present_family};
	if (d->gfx_family != d->present_family) {
		ci.imageSharingMode = VK_SHARING_MODE_CONCURRENT;
		ci.queueFamilyIndexCount = 2;
		ci.pQueueFamilyIndices = fam;
	} else {
		ci.imageSharingMode = VK_SHARING_MODE_EXCLUSIVE;
	}
	if (vkCreateSwapchainKHR(d->dev, &ci, nullptr, &d->swap) != VK_SUCCESS) {
		set_err(d, "vkCreateSwapchainKHR failed");
		return GPU_ERR_SWAPCHAIN;
	}
	d->img_count = 0;
	vkGetSwapchainImagesKHR(d->dev, d->swap, &d->img_count, nullptr);
	if (d->img_count > MAX_IMAGES)
		d->img_count = MAX_IMAGES;
	vkGetSwapchainImagesKHR(d->dev, d->swap, &d->img_count, d->images);

	for (uint32_t i = 0; i < d->img_count; i++) {
		VkImageViewCreateInfo vi{};
		vi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
		vi.image = d->images[i];
		vi.viewType = VK_IMAGE_VIEW_TYPE_2D;
		vi.format = d->fmt;
		vi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
		vi.subresourceRange.levelCount = 1;
		vi.subresourceRange.layerCount = 1;
		if (vkCreateImageView(d->dev, &vi, nullptr, &d->views[i]) != VK_SUCCESS) {
			set_err(d, "swapchain image view failed");
			return GPU_ERR_SWAPCHAIN;
		}
	}
	return GPU_OK;
}

static int
create_targets(gpu_device *d)
{
	d->depth_fmt = VK_FORMAT_D32_SFLOAT;
	d->has_depth = 1;

	/* depth image */
	{
		VkImageCreateInfo ii{};
		ii.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
		ii.imageType = VK_IMAGE_TYPE_2D;
		ii.format = d->depth_fmt;
		ii.extent = {d->extent.width, d->extent.height, 1};
		ii.mipLevels = 1;
		ii.arrayLayers = 1;
		ii.samples = d->samples;
		ii.tiling = VK_IMAGE_TILING_OPTIMAL;
		ii.usage = VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT;
		ii.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
		VmaAllocationCreateInfo ai{};
		ai.usage = VMA_MEMORY_USAGE_AUTO;
		if (vmaCreateImage(d->vma, &ii, &ai, &d->depth_img, &d->depth_alloc, nullptr) != VK_SUCCESS) {
			set_err(d, "depth image alloc failed");
			return GPU_ERR_SWAPCHAIN;
		}
		VkImageViewCreateInfo vi{};
		vi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
		vi.image = d->depth_img;
		vi.viewType = VK_IMAGE_VIEW_TYPE_2D;
		vi.format = d->depth_fmt;
		vi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_DEPTH_BIT;
		vi.subresourceRange.levelCount = 1;
		vi.subresourceRange.layerCount = 1;
		vkCreateImageView(d->dev, &vi, nullptr, &d->depth_view);
	}

	/* msaa color resolve target */
	if (d->samples != VK_SAMPLE_COUNT_1_BIT) {
		VkImageCreateInfo ii{};
		ii.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
		ii.imageType = VK_IMAGE_TYPE_2D;
		ii.format = d->fmt;
		ii.extent = {d->extent.width, d->extent.height, 1};
		ii.mipLevels = 1;
		ii.arrayLayers = 1;
		ii.samples = d->samples;
		ii.tiling = VK_IMAGE_TILING_OPTIMAL;
		ii.usage = VK_IMAGE_USAGE_TRANSIENT_ATTACHMENT_BIT |
		           VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT;
		ii.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
		VmaAllocationCreateInfo ai{};
		ai.usage = VMA_MEMORY_USAGE_AUTO;
		if (vmaCreateImage(d->vma, &ii, &ai, &d->msaa_img, &d->msaa_alloc, nullptr) != VK_SUCCESS) {
			set_err(d, "msaa image alloc failed");
			return GPU_ERR_SWAPCHAIN;
		}
		VkImageViewCreateInfo vi{};
		vi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
		vi.image = d->msaa_img;
		vi.viewType = VK_IMAGE_VIEW_TYPE_2D;
		vi.format = d->fmt;
		vi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
		vi.subresourceRange.levelCount = 1;
		vi.subresourceRange.layerCount = 1;
		vkCreateImageView(d->dev, &vi, nullptr, &d->msaa_view);
	}
	return GPU_OK;
}

static int
create_render_pass(gpu_device *d)
{
	int ms = d->samples != VK_SAMPLE_COUNT_1_BIT;
	std::vector<VkAttachmentDescription> atts;
	VkAttachmentReference color_ref{};
	VkAttachmentReference depth_ref{};
	VkAttachmentReference resolve_ref{};

	/* 0: color (msaa или прямой swapchain) */
	VkAttachmentDescription color{};
	color.format = d->fmt;
	color.samples = d->samples;
	color.loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR;
	color.storeOp = ms ? VK_ATTACHMENT_STORE_OP_DONT_CARE : VK_ATTACHMENT_STORE_OP_STORE;
	color.stencilLoadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE;
	color.stencilStoreOp = VK_ATTACHMENT_STORE_OP_DONT_CARE;
	color.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	color.finalLayout = ms ? VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL
	                       : VK_IMAGE_LAYOUT_PRESENT_SRC_KHR;
	color_ref.attachment = 0;
	color_ref.layout = VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL;
	atts.push_back(color);

	/* 1: depth */
	VkAttachmentDescription depth{};
	depth.format = d->depth_fmt;
	depth.samples = d->samples;
	depth.loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR;
	depth.storeOp = VK_ATTACHMENT_STORE_OP_DONT_CARE;
	depth.stencilLoadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE;
	depth.stencilStoreOp = VK_ATTACHMENT_STORE_OP_DONT_CARE;
	depth.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	depth.finalLayout = VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL;
	depth_ref.attachment = 1;
	depth_ref.layout = VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL;
	atts.push_back(depth);

	/* 2: resolve target (swapchain) при msaa */
	if (ms) {
		VkAttachmentDescription resolve{};
		resolve.format = d->fmt;
		resolve.samples = VK_SAMPLE_COUNT_1_BIT;
		resolve.loadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE;
		resolve.storeOp = VK_ATTACHMENT_STORE_OP_STORE;
		resolve.stencilLoadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE;
		resolve.stencilStoreOp = VK_ATTACHMENT_STORE_OP_DONT_CARE;
		resolve.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
		resolve.finalLayout = VK_IMAGE_LAYOUT_PRESENT_SRC_KHR;
		resolve_ref.attachment = 2;
		resolve_ref.layout = VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL;
		atts.push_back(resolve);
	}

	VkSubpassDescription sub{};
	sub.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS;
	sub.colorAttachmentCount = 1;
	sub.pColorAttachments = &color_ref;
	sub.pDepthStencilAttachment = &depth_ref;
	if (ms)
		sub.pResolveAttachments = &resolve_ref;

	VkSubpassDependency deps[2]{};
	deps[0].srcSubpass = VK_SUBPASS_EXTERNAL;
	deps[0].dstSubpass = 0;
	deps[0].srcStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT |
	                       VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
	deps[0].dstStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT |
	                       VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
	deps[0].dstAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT |
	                        VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_WRITE_BIT;

	VkRenderPassCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO;
	ci.attachmentCount = (uint32_t)atts.size();
	ci.pAttachments = atts.data();
	ci.subpassCount = 1;
	ci.pSubpasses = &sub;
	ci.dependencyCount = 1;
	ci.pDependencies = deps;
	if (vkCreateRenderPass(d->dev, &ci, nullptr, &d->pass) != VK_SUCCESS) {
		set_err(d, "vkCreateRenderPass failed");
		return GPU_ERR_SWAPCHAIN;
	}
	return GPU_OK;
}

static int
create_framebuffers(gpu_device *d)
{
	int ms = d->samples != VK_SAMPLE_COUNT_1_BIT;
	for (uint32_t i = 0; i < d->img_count; i++) {
		VkImageView att[3];
		uint32_t n;
		if (ms) {
			att[0] = d->msaa_view;
			att[1] = d->depth_view;
			att[2] = d->views[i];
			n = 3;
		} else {
			att[0] = d->views[i];
			att[1] = d->depth_view;
			n = 2;
		}
		VkFramebufferCreateInfo ci{};
		ci.sType = VK_STRUCTURE_TYPE_FRAMEBUFFER_CREATE_INFO;
		ci.renderPass = d->pass;
		ci.attachmentCount = n;
		ci.pAttachments = att;
		ci.width = d->extent.width;
		ci.height = d->extent.height;
		ci.layers = 1;
		if (vkCreateFramebuffer(d->dev, &ci, nullptr, &d->fbs[i]) != VK_SUCCESS) {
			set_err(d, "vkCreateFramebuffer failed");
			return GPU_ERR_SWAPCHAIN;
		}
	}
	return GPU_OK;
}

static void
destroy_swapchain(gpu_device *d)
{
	if (!d->dev)
		return;
	for (uint32_t i = 0; i < d->img_count; i++) {
		if (d->fbs[i]) { vkDestroyFramebuffer(d->dev, d->fbs[i], nullptr); d->fbs[i] = VK_NULL_HANDLE; }
		if (d->views[i]) { vkDestroyImageView(d->dev, d->views[i], nullptr); d->views[i] = VK_NULL_HANDLE; }
	}
	if (d->depth_view) { vkDestroyImageView(d->dev, d->depth_view, nullptr); d->depth_view = VK_NULL_HANDLE; }
	if (d->depth_img) { vmaDestroyImage(d->vma, d->depth_img, d->depth_alloc); d->depth_img = VK_NULL_HANDLE; }
	if (d->msaa_view) { vkDestroyImageView(d->dev, d->msaa_view, nullptr); d->msaa_view = VK_NULL_HANDLE; }
	if (d->msaa_img) { vmaDestroyImage(d->vma, d->msaa_img, d->msaa_alloc); d->msaa_img = VK_NULL_HANDLE; }
	if (d->pass) { vkDestroyRenderPass(d->dev, d->pass, nullptr); d->pass = VK_NULL_HANDLE; }
	if (d->swap) { vkDestroySwapchainKHR(d->dev, d->swap, nullptr); d->swap = VK_NULL_HANDLE; }
}

static int
recreate_swapchain(gpu_device *d)
{
	int w = 0, h = 0;
	glfwGetFramebufferSize(d->win, &w, &h);
	while (w == 0 || h == 0) {
		glfwGetFramebufferSize(d->win, &w, &h);
		glfwWaitEvents();
	}
	vkDeviceWaitIdle(d->dev);
	destroy_swapchain(d);
	int rc;
	if ((rc = create_swapchain(d)) != GPU_OK) return rc;
	if ((rc = create_targets(d)) != GPU_OK) return rc;
	if ((rc = create_render_pass(d)) != GPU_OK) return rc;
	if ((rc = create_framebuffers(d)) != GPU_OK) return rc;
	d->resize_pending = 0;
	return GPU_OK;
}

static int
create_commands_sync(gpu_device *d)
{
	VkCommandPoolCreateInfo pci{};
	pci.sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO;
	pci.flags = VK_COMMAND_POOL_CREATE_RESET_COMMAND_BUFFER_BIT;
	pci.queueFamilyIndex = d->gfx_family;
	if (vkCreateCommandPool(d->dev, &pci, nullptr, &d->pool) != VK_SUCCESS) {
		set_err(d, "vkCreateCommandPool failed");
		return GPU_ERR_DEVICE;
	}
	VkCommandBufferAllocateInfo ai{};
	ai.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO;
	ai.commandPool = d->pool;
	ai.level = VK_COMMAND_BUFFER_LEVEL_PRIMARY;
	ai.commandBufferCount = MAX_FRAMES;
	if (vkAllocateCommandBuffers(d->dev, &ai, d->cmd) != VK_SUCCESS) {
		set_err(d, "vkAllocateCommandBuffers failed");
		return GPU_ERR_DEVICE;
	}
	for (uint32_t i = 0; i < MAX_FRAMES; i++) {
		VkSemaphoreCreateInfo si{};
		si.sType = VK_STRUCTURE_TYPE_SEMAPHORE_CREATE_INFO;
		VkFenceCreateInfo fi{};
		fi.sType = VK_STRUCTURE_TYPE_FENCE_CREATE_INFO;
		fi.flags = VK_FENCE_CREATE_SIGNALED_BIT;
		if (vkCreateSemaphore(d->dev, &si, nullptr, &d->avail[i]) != VK_SUCCESS ||
		    vkCreateFence(d->dev, &fi, nullptr, &d->in_flight[i]) != VK_SUCCESS) {
			set_err(d, "sync object creation failed");
			return GPU_ERR_DEVICE;
		}
	}
	for (uint32_t i = 0; i < MAX_IMAGES; i++) {
		VkSemaphoreCreateInfo si{};
		si.sType = VK_STRUCTURE_TYPE_SEMAPHORE_CREATE_INFO;
		if (vkCreateSemaphore(d->dev, &si, nullptr, &d->done[i]) != VK_SUCCESS) {
			set_err(d, "render-finished semaphore failed");
			return GPU_ERR_DEVICE;
		}
	}
	/* большой descriptor pool под апдейты на кадр */
	VkDescriptorPoolSize sizes[3]{};
	sizes[0].type = VK_DESCRIPTOR_TYPE_COMBINED_IMAGE_SAMPLER;
	sizes[0].descriptorCount = 4096;
	sizes[1].type = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
	sizes[1].descriptorCount = 4096;
	sizes[2].type = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
	sizes[2].descriptorCount = 4096;
	VkDescriptorPoolCreateInfo dpi{};
	dpi.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO;
	dpi.flags = VK_DESCRIPTOR_POOL_CREATE_FREE_DESCRIPTOR_SET_BIT;
	dpi.maxSets = 4096;
	dpi.poolSizeCount = 3;
	dpi.pPoolSizes = sizes;
	if (vkCreateDescriptorPool(d->dev, &dpi, nullptr, &d->desc_pool) != VK_SUCCESS) {
		set_err(d, "descriptor pool failed");
		return GPU_ERR_DEVICE;
	}
	return GPU_OK;
}

/* ---------- ресурсы ---------- */

extern "C" gpu_buffer
gpu_buffer_create(gpu_device *d, uint64_t size, int usage, int mem)
{
	VkBufferUsageFlags u = 0;
	if (usage & GPU_BUF_VERTEX) u |= VK_BUFFER_USAGE_VERTEX_BUFFER_BIT;
	if (usage & GPU_BUF_INDEX) u |= VK_BUFFER_USAGE_INDEX_BUFFER_BIT;
	if (usage & GPU_BUF_UNIFORM) u |= VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT;
	if (usage & GPU_BUF_STORAGE) u |= VK_BUFFER_USAGE_STORAGE_BUFFER_BIT;
	if (usage & GPU_BUF_TRANSFER_SRC) u |= VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
	if (usage & GPU_BUF_TRANSFER_DST) u |= VK_BUFFER_USAGE_TRANSFER_DST_BIT;
	if (mem == GPU_MEM_GPU) u |= VK_BUFFER_USAGE_TRANSFER_DST_BIT;

	VkBufferCreateInfo bi{};
	bi.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO;
	bi.size = size;
	bi.usage = u;
	bi.sharingMode = VK_SHARING_MODE_EXCLUSIVE;

	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	if (mem == GPU_MEM_CPU_TO_GPU) {
		ai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_SEQUENTIAL_WRITE_BIT |
		           VMA_ALLOCATION_CREATE_MAPPED_BIT;
	} else if (mem == GPU_MEM_GPU_TO_CPU) {
		ai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_RANDOM_BIT |
		           VMA_ALLOCATION_CREATE_MAPPED_BIT;
	}

	Buffer b{};
	if (vmaCreateBuffer(d->vma, &bi, &ai, &b.buf, &b.alloc, &b.info) != VK_SUCCESS) {
		set_err(d, "vmaCreateBuffer failed");
		return 0;
	}
	b.size = size;
	b.usage = usage;
	b.mem = mem;
	uint32_t id = pool_alloc(d->buffers, b);
	auto_name(d, VK_OBJECT_TYPE_BUFFER, (uint64_t)b.buf, "buffer", id);
	return id;
}

extern "C" void
gpu_buffer_destroy(gpu_device *d, gpu_buffer id)
{
	Buffer *b = pool_get(d->buffers, id);
	if (!b)
		return;
	vmaDestroyBuffer(d->vma, b->buf, b->alloc);
	b->alive = 0;
}

extern "C" int
gpu_buffer_upload(gpu_device *d, gpu_buffer id, uint64_t off, const void *data, uint64_t size)
{
	Buffer *b = pool_get(d->buffers, id);
	if (!b) {
		set_err(d, "upload: invalid buffer");
		return GPU_ERR_RESOURCE;
	}
	if (b->mem != GPU_MEM_GPU) {
		/* host-visible: пишем напрямую */
		char *p = (char *)b->info.pMappedData;
		if (!p) {
			void *mp;
			vmaMapMemory(d->vma, b->alloc, &mp);
			memcpy((char *)mp + off, data, size);
			vmaUnmapMemory(d->vma, b->alloc);
		} else {
			memcpy(p + off, data, size);
		}
		vmaFlushAllocation(d->vma, b->alloc, off, size);
		return GPU_OK;
	}
	/* device-local через staging */
	VkBufferCreateInfo si{};
	si.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO;
	si.size = size;
	si.usage = VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	ai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_SEQUENTIAL_WRITE_BIT |
	           VMA_ALLOCATION_CREATE_MAPPED_BIT;
	VkBuffer staging;
	VmaAllocation salloc;
	VmaAllocationInfo sinfo;
	if (vmaCreateBuffer(d->vma, &si, &ai, &staging, &salloc, &sinfo) != VK_SUCCESS) {
		set_err(d, "staging buffer failed");
		return GPU_ERR_RESOURCE;
	}
	memcpy(sinfo.pMappedData, data, size);
	vmaFlushAllocation(d->vma, salloc, 0, size);

	VkCommandBuffer cb = begin_oneshot(d);
	VkBufferCopy region{};
	region.dstOffset = off;
	region.size = size;
	vkCmdCopyBuffer(cb, staging, b->buf, 1, &region);
	end_oneshot(d, cb);
	vmaDestroyBuffer(d->vma, staging, salloc);
	return GPU_OK;
}

extern "C" void *
gpu_buffer_map(gpu_device *d, gpu_buffer id)
{
	Buffer *b = pool_get(d->buffers, id);
	if (!b || b->mem == GPU_MEM_GPU)
		return nullptr;
	if (b->info.pMappedData)
		return b->info.pMappedData;
	void *p = nullptr;
	vmaMapMemory(d->vma, b->alloc, &p);
	return p;
}

extern "C" void
gpu_buffer_unmap(gpu_device *d, gpu_buffer id)
{
	Buffer *b = pool_get(d->buffers, id);
	if (!b || b->info.pMappedData)
		return;
	vmaUnmapMemory(d->vma, b->alloc);
}

extern "C" int
gpu_buffer_read(gpu_device *d, gpu_buffer id, uint64_t off, uint64_t size,
    void *out, uint64_t out_size)
{
	Buffer *b = pool_get(d->buffers, id);
	if (!b || !out || size == 0)
		return GPU_ERR_RESOURCE;
	if (size > out_size)
		size = out_size;

	/* дожидаемся предыдущей работы */
	if (d->dev)
		vkDeviceWaitIdle(d->dev);

	/* временный command buffer */
	VkCommandBuffer cb;
	VkCommandBufferAllocateInfo ai{};
	ai.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO;
	ai.commandPool = d->pool;
	ai.level = VK_COMMAND_BUFFER_LEVEL_PRIMARY;
	ai.commandBufferCount = 1;
	if (vkAllocateCommandBuffers(d->dev, &ai, &cb) != VK_SUCCESS)
		return GPU_ERR_RESOURCE;

	/* staging буфер host-visible */
	VkBufferCreateInfo sbi{};
	sbi.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO;
	sbi.size = size;
	sbi.usage = VK_BUFFER_USAGE_TRANSFER_DST_BIT;
	VmaAllocation sci{};
	VmaAllocationCreateInfo sai{};
	sai.usage = VMA_MEMORY_USAGE_AUTO;
	sai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_RANDOM_BIT | VMA_ALLOCATION_CREATE_MAPPED_BIT;
	VkBuffer staging = VK_NULL_HANDLE;
	if (vmaCreateBuffer(d->vma, &sbi, &sai, &staging, &sci, nullptr) != VK_SUCCESS) {
		vkFreeCommandBuffers(d->dev, d->pool, 1, &cb);
		return GPU_ERR_RESOURCE;
	}

	VkCommandBufferBeginInfo bi{};
	bi.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO;
	vkBeginCommandBuffer(cb, &bi);

	/* делаем compute-записи видимыми для transfer */
	VkBufferMemoryBarrier bar{};
	bar.sType = VK_STRUCTURE_TYPE_BUFFER_MEMORY_BARRIER;
	bar.srcAccessMask = VK_ACCESS_SHADER_WRITE_BIT;
	bar.dstAccessMask = VK_ACCESS_TRANSFER_READ_BIT;
	bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.buffer = b->buf;
	bar.offset = 0;
	bar.size = VK_WHOLE_SIZE;
	vkCmdPipelineBarrier(cb,
	    VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
	    VK_PIPELINE_STAGE_TRANSFER_BIT,
	    0, 0, nullptr, 1, &bar, 0, nullptr);

	VkBufferCopy cp{};
	cp.srcOffset = off;
	cp.size = size;
	vkCmdCopyBuffer(cb, b->buf, staging, 1, &cp);
	vkEndCommandBuffer(cb);

	VkFence fence = VK_NULL_HANDLE;
	VkFenceCreateInfo fi{};
	fi.sType = VK_STRUCTURE_TYPE_FENCE_CREATE_INFO;
	vkCreateFence(d->dev, &fi, nullptr, &fence);

	VkSubmitInfo si{};
	si.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO;
	si.commandBufferCount = 1;
	si.pCommandBuffers = &cb;
	vkQueueSubmit(d->gfx_queue, 1, &si, fence);
	vkWaitForFences(d->dev, 1, &fence, VK_TRUE, UINT64_MAX);

	void *mapped = nullptr;
	vmaMapMemory(d->vma, sci, &mapped);
	memcpy(out, mapped, size);
	vmaUnmapMemory(d->vma, sci);

	vmaDestroyBuffer(d->vma, staging, sci);
	vkDestroyFence(d->dev, fence, nullptr);
	vkFreeCommandBuffers(d->dev, d->pool, 1, &cb);
	return GPU_OK;
}

static void
transition(VkCommandBuffer cb, VkImage img, VkImageLayout from, VkImageLayout to, uint32_t mips)
{
	VkImageMemoryBarrier bar{};
	bar.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER;
	bar.oldLayout = from;
	bar.newLayout = to;
	bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.image = img;
	bar.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	bar.subresourceRange.levelCount = mips;
	bar.subresourceRange.layerCount = 1;
	VkPipelineStageFlags src = VK_PIPELINE_STAGE_TOP_OF_PIPE_BIT;
	VkPipelineStageFlags dst = VK_PIPELINE_STAGE_TRANSFER_BIT;
	if (from == VK_IMAGE_LAYOUT_UNDEFINED && to == VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL) {
		bar.srcAccessMask = 0;
		bar.dstAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT;
	} else if (from == VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL &&
	           to == VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL) {
		bar.srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT;
		bar.dstAccessMask = VK_ACCESS_SHADER_READ_BIT;
		src = VK_PIPELINE_STAGE_TRANSFER_BIT;
		dst = VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT;
	}
	vkCmdPipelineBarrier(cb, src, dst, 0, 0, nullptr, 0, nullptr, 1, &bar);
}

/* layout-коды для CMD_TEXTURE_BARRIER (0..3) */
static VkImageLayout
tex_layout(uint32_t c)
{
	switch (c) {
	case 1: return VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL;
	case 2: return VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	case 3: return VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL;
	case 4: return VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL;
	case 5: return VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL;
	default: return VK_IMAGE_LAYOUT_UNDEFINED;
	}
}

static VkAccessFlags
tex_access(VkImageLayout l)
{
	switch (l) {
	case VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL: return VK_ACCESS_TRANSFER_WRITE_BIT;
	case VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL: return VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT;
	case VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL: return VK_ACCESS_SHADER_READ_BIT;
	case VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL: return VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_WRITE_BIT;
	case VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL: return VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_READ_BIT;
	default: return 0;
	}
}

static VkPipelineStageFlags
tex_stage(VkImageLayout l)
{
	switch (l) {
	case VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL: return VK_PIPELINE_STAGE_TRANSFER_BIT;
	case VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL: return VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
	case VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL: return VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT;
	case VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL:
		return VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT | VK_PIPELINE_STAGE_LATE_FRAGMENT_TESTS_BIT;
	case VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL:
		return VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT | VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
	default: return VK_PIPELINE_STAGE_TOP_OF_PIPE_BIT;
	}
}

extern "C" gpu_texture
gpu_texture_create(gpu_device *d, uint32_t w, uint32_t h, int format, int mips)
{
	if (mips < 1) mips = 1;
	VkFormat fmt = to_vk_format(format);
	VkImageCreateInfo ii{};
	ii.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
	ii.imageType = VK_IMAGE_TYPE_2D;
	ii.format = fmt;
	ii.extent = {w, h, 1};
	ii.mipLevels = (uint32_t)mips;
	ii.arrayLayers = 1;
	ii.samples = VK_SAMPLE_COUNT_1_BIT;
	ii.tiling = VK_IMAGE_TILING_OPTIMAL;
	ii.usage = VK_IMAGE_USAGE_TRANSFER_DST_BIT | VK_IMAGE_USAGE_SAMPLED_BIT;
	if (mips > 1)
		ii.usage |= VK_IMAGE_USAGE_TRANSFER_SRC_BIT;
	ii.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;

	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;

	Texture t{};
	if (vmaCreateImage(d->vma, &ii, &ai, &t.img, &t.alloc, nullptr) != VK_SUCCESS) {
		set_err(d, "vmaCreateImage failed");
		return 0;
	}
	VkImageViewCreateInfo vi{};
	vi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
	vi.image = t.img;
	vi.viewType = VK_IMAGE_VIEW_TYPE_2D;
	vi.format = fmt;
	vi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	vi.subresourceRange.levelCount = (uint32_t)mips;
	vi.subresourceRange.layerCount = 1;
	vkCreateImageView(d->dev, &vi, nullptr, &t.view);
	t.w = w; t.h = h; t.mips = (uint32_t)mips;
	t.fmt = fmt;
	t.is_depth = (fmt == VK_FORMAT_D32_SFLOAT || fmt == VK_FORMAT_D24_UNORM_S8_UINT ||
	              fmt == VK_FORMAT_D16_UNORM);
	t.layout = VK_IMAGE_LAYOUT_UNDEFINED;
	uint32_t id = pool_alloc(d->textures, t);
	auto_name(d, VK_OBJECT_TYPE_IMAGE, (uint64_t)t.img, "texture", id);
	return id;
}

extern "C" void
gpu_texture_destroy(gpu_device *d, gpu_texture id)
{
	Texture *t = pool_get(d->textures, id);
	if (!t)
		return;
	vkDestroyImageView(d->dev, t->view, nullptr);
	vmaDestroyImage(d->vma, t->img, t->alloc);
	t->alive = 0;
}

static void
gen_mipmaps(gpu_device *d, VkCommandBuffer cb, Texture *t)
{
	int32_t mw = (int32_t)t->w, mh = (int32_t)t->h;
	for (uint32_t i = 1; i < t->mips; i++) {
		VkImageMemoryBarrier bar{};
		bar.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER;
		bar.image = t->img;
		bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
		bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
		bar.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
		bar.subresourceRange.levelCount = 1;
		bar.subresourceRange.layerCount = 1;
		bar.subresourceRange.baseMipLevel = i - 1;
		bar.oldLayout = VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL;
		bar.newLayout = VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL;
		bar.srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT;
		bar.dstAccessMask = VK_ACCESS_TRANSFER_READ_BIT;
		vkCmdPipelineBarrier(cb, VK_PIPELINE_STAGE_TRANSFER_BIT,
		    VK_PIPELINE_STAGE_TRANSFER_BIT, 0, 0, nullptr, 0, nullptr, 1, &bar);

		VkImageBlit blit{};
		blit.srcOffsets[1] = {mw, mh, 1};
		blit.srcSubresource.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
		blit.srcSubresource.mipLevel = i - 1;
		blit.srcSubresource.layerCount = 1;
		int32_t nw = mw > 1 ? mw / 2 : 1;
		int32_t nh = mh > 1 ? mh / 2 : 1;
		blit.dstOffsets[1] = {nw, nh, 1};
		blit.dstSubresource.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
		blit.dstSubresource.mipLevel = i;
		blit.dstSubresource.layerCount = 1;
		vkCmdBlitImage(cb, t->img, VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL,
		    t->img, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, 1, &blit, VK_FILTER_LINEAR);

		bar.oldLayout = VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL;
		bar.newLayout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
		bar.srcAccessMask = VK_ACCESS_TRANSFER_READ_BIT;
		bar.dstAccessMask = VK_ACCESS_SHADER_READ_BIT;
		vkCmdPipelineBarrier(cb, VK_PIPELINE_STAGE_TRANSFER_BIT,
		    VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT, 0, 0, nullptr, 0, nullptr, 1, &bar);
		mw = nw; mh = nh;
	}
	/* последний уровень */
	VkImageMemoryBarrier bar{};
	bar.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER;
	bar.image = t->img;
	bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
	bar.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	bar.subresourceRange.levelCount = 1;
	bar.subresourceRange.layerCount = 1;
	bar.subresourceRange.baseMipLevel = t->mips - 1;
	bar.oldLayout = VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL;
	bar.newLayout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	bar.srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT;
	bar.dstAccessMask = VK_ACCESS_SHADER_READ_BIT;
	vkCmdPipelineBarrier(cb, VK_PIPELINE_STAGE_TRANSFER_BIT,
	    VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT, 0, 0, nullptr, 0, nullptr, 1, &bar);
}

extern "C" int
gpu_texture_upload(gpu_device *d, gpu_texture id, const void *pixels, uint64_t size)
{
	Texture *t = pool_get(d->textures, id);
	if (!t) {
		set_err(d, "texture upload: invalid texture");
		return GPU_ERR_RESOURCE;
	}
	VkBufferCreateInfo si{};
	si.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO;
	si.size = size;
	si.usage = VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	ai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_SEQUENTIAL_WRITE_BIT |
	           VMA_ALLOCATION_CREATE_MAPPED_BIT;
	VkBuffer staging;
	VmaAllocation salloc;
	VmaAllocationInfo sinfo;
	if (vmaCreateBuffer(d->vma, &si, &ai, &staging, &salloc, &sinfo) != VK_SUCCESS) {
		set_err(d, "texture staging failed");
		return GPU_ERR_RESOURCE;
	}
	memcpy(sinfo.pMappedData, pixels, size);
	vmaFlushAllocation(d->vma, salloc, 0, size);

	VkCommandBuffer cb = begin_oneshot(d);
	transition(cb, t->img, VK_IMAGE_LAYOUT_UNDEFINED, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, t->mips);
	VkBufferImageCopy region{};
	region.imageSubresource.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	region.imageSubresource.layerCount = 1;
	region.imageExtent = {t->w, t->h, 1};
	vkCmdCopyBufferToImage(cb, staging, t->img, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, 1, &region);
	if (t->mips > 1) {
		gen_mipmaps(d, cb, t);
	} else {
		transition(cb, t->img, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL,
		    VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL, 1);
	}
	end_oneshot(d, cb);
	t->layout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	vmaDestroyBuffer(d->vma, staging, salloc);
	return GPU_OK;
}

/* gpu_texture_upload_mip: конкретный mip без генерации цепочки */
extern "C" int
gpu_texture_upload_mip(gpu_device *d, gpu_texture id, uint32_t level, const void *pixels, uint64_t size)
{
	Texture *t = pool_get(d->textures, id);
	if (!t) {
		set_err(d, "texture upload mip: invalid texture");
		return GPU_ERR_RESOURCE;
	}
	if (level >= (uint32_t)t->mips) {
		set_err(d, "texture upload mip: level out of range");
		return GPU_ERR_RESOURCE;
	}
	uint32_t lw = t->w >> level;
	uint32_t lh = t->h >> level;
	if (lw == 0) lw = 1;
	if (lh == 0) lh = 1;

	VkBufferCreateInfo si{};
	si.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO;
	si.size = size;
	si.usage = VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	ai.flags = VMA_ALLOCATION_CREATE_HOST_ACCESS_SEQUENTIAL_WRITE_BIT |
	           VMA_ALLOCATION_CREATE_MAPPED_BIT;
	VkBuffer staging;
	VmaAllocation salloc;
	VmaAllocationInfo sinfo;
	if (vmaCreateBuffer(d->vma, &si, &ai, &staging, &salloc, &sinfo) != VK_SUCCESS) {
		set_err(d, "texture staging mip failed");
		return GPU_ERR_RESOURCE;
	}
	memcpy(sinfo.pMappedData, pixels, size);
	vmaFlushAllocation(d->vma, salloc, 0, size);

	VkCommandBuffer cb = begin_oneshot(d);
	VkImageLayout dst = VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL;
	if (t->layout != VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL)
		transition(cb, t->img, t->layout, dst, t->mips);
	VkBufferImageCopy region{};
	region.imageSubresource.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	region.imageSubresource.mipLevel = level;
	region.imageSubresource.layerCount = 1;
	region.imageExtent = {lw, lh, 1};
	vkCmdCopyBufferToImage(cb, staging, t->img, dst, 1, &region);
	transition(cb, t->img, dst, VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL, t->mips);
	end_oneshot(d, cb);
	t->layout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	vmaDestroyBuffer(d->vma, staging, salloc);
	return GPU_OK;
}

extern "C" gpu_sampler
gpu_sampler_create(gpu_device *d, int filter_linear, int repeat,
    int mips, uint32_t anisotropy, int compare)
{
	VkSamplerCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_SAMPLER_CREATE_INFO;
	ci.magFilter = filter_linear ? VK_FILTER_LINEAR : VK_FILTER_NEAREST;
	ci.minFilter = ci.magFilter;
	ci.mipmapMode = filter_linear ? VK_SAMPLER_MIPMAP_MODE_LINEAR
	                              : VK_SAMPLER_MIPMAP_MODE_NEAREST;
	VkSamplerAddressMode am = repeat ? VK_SAMPLER_ADDRESS_MODE_REPEAT
	                                 : VK_SAMPLER_ADDRESS_MODE_CLAMP_TO_EDGE;
	ci.addressModeU = am;
	ci.addressModeV = am;
	ci.addressModeW = am;
	ci.borderColor = VK_BORDER_COLOR_INT_OPAQUE_BLACK;
	ci.maxLod = mips > 1 ? (float)mips : 0.0f;
	ci.compareEnable = compare ? VK_TRUE : VK_FALSE;
	if (compare)
		ci.compareOp = (VkCompareOp)compare;
	if (anisotropy > 1 && d->props.limits.maxSamplerAnisotropy >= (float)anisotropy) {
		ci.anisotropyEnable = VK_TRUE;
		ci.maxAnisotropy = (float)anisotropy;
	}
	Sampler s{};
	if (vkCreateSampler(d->dev, &ci, nullptr, &s.handle) != VK_SUCCESS) {
		set_err(d, "vkCreateSampler failed");
		return 0;
	}
	return pool_alloc(d->samplers, s);
}

extern "C" void
gpu_sampler_destroy(gpu_device *d, gpu_sampler id)
{
	Sampler *s = pool_get(d->samplers, id);
	if (!s)
		return;
	vkDestroySampler(d->dev, s->handle, nullptr);
	s->alive = 0;
}

/* ---------- шейдеры ---------- */

static VkShaderModule
make_module(gpu_device *d, const uint32_t *code, size_t bytes)
{
	VkShaderModuleCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO;
	ci.codeSize = bytes;
	ci.pCode = code;
	VkShaderModule m = VK_NULL_HANDLE;
	if (vkCreateShaderModule(d->dev, &ci, nullptr, &m) != VK_SUCCESS) {
		set_err(d, "vkCreateShaderModule failed");
		return VK_NULL_HANDLE;
	}
	return m;
}

extern "C" gpu_shader
gpu_shader_glsl(gpu_device *d, int stage, const char *src, const char *name)
{
	shaderc_shader_kind kind = shaderc_glsl_vertex_shader;
	if (stage == GPU_STAGE_FRAGMENT)
		kind = shaderc_glsl_fragment_shader;
	else if (stage == GPU_STAGE_COMPUTE)
		kind = shaderc_glsl_compute_shader;

	shaderc_compile_options_t opts = shaderc_compile_options_initialize();
	shaderc_compile_options_set_optimization_level(opts, shaderc_optimization_level_performance);
	shaderc_compile_options_set_target_env(opts, shaderc_target_env_vulkan,
	    shaderc_env_version_vulkan_1_3);

	shaderc_compilation_result_t res = shaderc_compile_into_spv(
	    d->shaderc, src, strlen(src), kind, name ? name : "shader", "main", opts);
	shaderc_compile_options_release(opts);

	if (shaderc_result_get_compilation_status(res) != shaderc_compilation_status_success) {
		set_err(d, shaderc_result_get_error_message(res));
		shaderc_result_release(res);
		return 0;
	}
	size_t bytes = shaderc_result_get_length(res);
	const uint32_t *code = (const uint32_t *)shaderc_result_get_bytes(res);
	VkShaderModule m = make_module(d, code, bytes);
	shaderc_result_release(res);
	if (!m)
		return 0;
	Shader s{};
	s.mod = m;
	s.stage = stage;
	return pool_alloc(d->shaders, s);
}

extern "C" gpu_shader
gpu_shader_spirv(gpu_device *d, const uint32_t *code, uint64_t words)
{
	VkShaderModule m = make_module(d, code, (size_t)words * 4);
	if (!m)
		return 0;
	Shader s{};
	s.mod = m;
	s.stage = -1;
	return pool_alloc(d->shaders, s);
}

extern "C" void
gpu_shader_destroy(gpu_device *d, gpu_shader id)
{
	Shader *s = pool_get(d->shaders, id);
	if (!s)
		return;
	vkDestroyShaderModule(d->dev, s->mod, nullptr);
	s->alive = 0;
}

/* ---------- descriptor set layout ---------- */

#define MAX_TEX_BIND 8
#define MAX_STORAGE 8

static int
create_set_layout(gpu_device *d)
{
	VkDescriptorSetLayoutBinding b[1 + MAX_TEX_BIND + 1]{};
	b[0].binding = 0;
	b[0].descriptorType = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
	b[0].descriptorCount = 1;
	b[0].stageFlags = VK_SHADER_STAGE_VERTEX_BIT | VK_SHADER_STAGE_FRAGMENT_BIT;
	for (uint32_t i = 0; i < MAX_TEX_BIND; i++) {
		b[1 + i].binding = 1 + i;
		b[1 + i].descriptorType = VK_DESCRIPTOR_TYPE_COMBINED_IMAGE_SAMPLER;
		b[1 + i].descriptorCount = 1;
		b[1 + i].stageFlags = VK_SHADER_STAGE_FRAGMENT_BIT;
	}
	/* binding 9: storage для skinning, опционален */
	b[1 + MAX_TEX_BIND].binding = 9;
	b[1 + MAX_TEX_BIND].descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
	b[1 + MAX_TEX_BIND].descriptorCount = 1;
	b[1 + MAX_TEX_BIND].stageFlags = VK_SHADER_STAGE_VERTEX_BIT;
	VkDescriptorSetLayoutCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO;
	ci.bindingCount = 1 + MAX_TEX_BIND + 1;
	ci.pBindings = b;
	if (vkCreateDescriptorSetLayout(d->dev, &ci, nullptr, &d->set_layout) != VK_SUCCESS) {
		set_err(d, "descriptor set layout failed");
		return GPU_ERR_PIPELINE;
	}
	return GPU_OK;
}

/* ---------- пайплайны ---------- */

extern "C" gpu_pipeline
gpu_pipeline_create(gpu_device *d, struct gpu_pipeline_desc desc)
{
	Shader *vs = pool_get(d->shaders, desc.vertex);
	Shader *fs = desc.fragment ? pool_get(d->shaders, desc.fragment) : nullptr;
	if (!vs) {
		set_err(d, "pipeline: invalid vertex shader handle");
		return 0;
	}
	if (desc.push_size > d->props.limits.maxPushConstantsSize) {
		set_err(d, "pipeline: push_size превышает maxPushConstantsSize");
		return 0;
	}

	VkPipelineShaderStageCreateInfo stages[2]{};
	uint32_t stage_count = 0;
	stages[stage_count].sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO;
	stages[stage_count].stage = VK_SHADER_STAGE_VERTEX_BIT;
	stages[stage_count].module = vs->mod;
	stages[stage_count].pName = "main";
	stage_count++;
	if (fs) {
		stages[stage_count].sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO;
		stages[stage_count].stage = VK_SHADER_STAGE_FRAGMENT_BIT;
		stages[stage_count].module = fs->mod;
		stages[stage_count].pName = "main";
		stage_count++;
	}

	VkVertexInputBindingDescription bind[2]{};
	bind[0].binding = 0;
	bind[0].stride = desc.stride;
	bind[0].inputRate = VK_VERTEX_INPUT_RATE_VERTEX;
	bind[1].binding = 1;
	bind[1].stride = desc.instance_stride;
	bind[1].inputRate = VK_VERTEX_INPUT_RATE_INSTANCE;

	std::vector<VkVertexInputAttributeDescription> attrs;
	uint32_t max_binding = 0;
	for (uint32_t i = 0; i < desc.attr_count; i++) {
		VkVertexInputAttributeDescription a{};
		a.location = desc.attrs[i].location;
		a.binding = desc.attrs[i].instance ? 1 : 0;
		a.offset = desc.attrs[i].offset;
		a.format = to_vk_attr_format(desc.attrs[i].format);
		attrs.push_back(a);
		if (a.binding > max_binding)
			max_binding = a.binding;
	}

	VkPipelineVertexInputStateCreateInfo vin{};
	vin.sType = VK_STRUCTURE_TYPE_PIPELINE_VERTEX_INPUT_STATE_CREATE_INFO;
	if (desc.stride > 0 || desc.instance_stride > 0) {
		vin.vertexBindingDescriptionCount = max_binding + 1;
		vin.pVertexBindingDescriptions = bind;
	}
	vin.vertexAttributeDescriptionCount = (uint32_t)attrs.size();
	vin.pVertexAttributeDescriptions = attrs.data();

	VkPrimitiveTopology topo = VK_PRIMITIVE_TOPOLOGY_TRIANGLE_LIST;
	switch (desc.topology) {
	case 1: topo = VK_PRIMITIVE_TOPOLOGY_TRIANGLE_STRIP; break;
	case 2: topo = VK_PRIMITIVE_TOPOLOGY_LINE_LIST; break;
	case 3: topo = VK_PRIMITIVE_TOPOLOGY_POINT_LIST; break;
	default: break;
	}
	VkPipelineInputAssemblyStateCreateInfo ia{};
	ia.sType = VK_STRUCTURE_TYPE_PIPELINE_INPUT_ASSEMBLY_STATE_CREATE_INFO;
	ia.topology = topo;

	VkPipelineViewportStateCreateInfo vp{};
	vp.sType = VK_STRUCTURE_TYPE_PIPELINE_VIEWPORT_STATE_CREATE_INFO;
	vp.viewportCount = 1;
	vp.scissorCount = 1;

	VkPipelineRasterizationStateCreateInfo rs{};
	rs.sType = VK_STRUCTURE_TYPE_PIPELINE_RASTERIZATION_STATE_CREATE_INFO;
	rs.polygonMode = VK_POLYGON_MODE_FILL;
	rs.lineWidth = 1.0f;
	rs.cullMode = desc.cull == 1 ? VK_CULL_MODE_BACK_BIT
	            : desc.cull == 2 ? VK_CULL_MODE_FRONT_BIT
	            : VK_CULL_MODE_NONE;
	rs.frontFace = VK_FRONT_FACE_COUNTER_CLOCKWISE;

	VkPipelineMultisampleStateCreateInfo ms{};
	ms.sType = VK_STRUCTURE_TYPE_PIPELINE_MULTISAMPLE_STATE_CREATE_INFO;
	ms.rasterizationSamples = d->samples;

	VkPipelineDepthStencilStateCreateInfo ds{};
	ds.sType = VK_STRUCTURE_TYPE_PIPELINE_DEPTH_STENCIL_STATE_CREATE_INFO;
	ds.depthTestEnable = desc.depth_test ? VK_TRUE : VK_FALSE;
	ds.depthWriteEnable = desc.depth_write ? VK_TRUE : VK_FALSE;
	ds.depthCompareOp = VK_COMPARE_OP_LESS_OR_EQUAL;

	VkPipelineColorBlendAttachmentState cba{};
	cba.colorWriteMask = VK_COLOR_COMPONENT_R_BIT | VK_COLOR_COMPONENT_G_BIT |
	                     VK_COLOR_COMPONENT_B_BIT | VK_COLOR_COMPONENT_A_BIT;
	if (desc.blend) {
		cba.blendEnable = VK_TRUE;
		switch (desc.blend) {
		case 2: /* add */
			cba.srcColorBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.dstColorBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.srcAlphaBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.dstAlphaBlendFactor = VK_BLEND_FACTOR_ONE;
			break;
		case 3: /* premultiplied */
			cba.srcColorBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.dstColorBlendFactor = VK_BLEND_FACTOR_ONE_MINUS_SRC_ALPHA;
			cba.srcAlphaBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.dstAlphaBlendFactor = VK_BLEND_FACTOR_ONE_MINUS_SRC_ALPHA;
			break;
		default: /* 1 = alpha */
			cba.srcColorBlendFactor = VK_BLEND_FACTOR_SRC_ALPHA;
			cba.dstColorBlendFactor = VK_BLEND_FACTOR_ONE_MINUS_SRC_ALPHA;
			cba.srcAlphaBlendFactor = VK_BLEND_FACTOR_ONE;
			cba.dstAlphaBlendFactor = VK_BLEND_FACTOR_ONE_MINUS_SRC_ALPHA;
			break;
		}
		cba.colorBlendOp = VK_BLEND_OP_ADD;
		cba.alphaBlendOp = VK_BLEND_OP_ADD;
	}
	VkPipelineColorBlendStateCreateInfo cb{};
	cb.sType = VK_STRUCTURE_TYPE_PIPELINE_COLOR_BLEND_STATE_CREATE_INFO;
	cb.attachmentCount = 1;
	cb.pAttachments = &cba;

	VkDynamicState dyn[2] = {VK_DYNAMIC_STATE_VIEWPORT, VK_DYNAMIC_STATE_SCISSOR};
	VkPipelineDynamicStateCreateInfo dsi{};
	dsi.sType = VK_STRUCTURE_TYPE_PIPELINE_DYNAMIC_STATE_CREATE_INFO;
	dsi.dynamicStateCount = 2;
	dsi.pDynamicStates = dyn;

	VkPushConstantRange pcr{};
	pcr.stageFlags = VK_SHADER_STAGE_VERTEX_BIT | VK_SHADER_STAGE_FRAGMENT_BIT;
	pcr.offset = 0;
	pcr.size = desc.push_size;

	VkPipelineLayoutCreateInfo pli{};
	pli.sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO;
	pli.setLayoutCount = 1;
	pli.pSetLayouts = &d->set_layout;
	if (desc.push_size > 0) {
		pli.pushConstantRangeCount = 1;
		pli.pPushConstantRanges = &pcr;
	}
	VkPipelineLayout layout;
	if (vkCreatePipelineLayout(d->dev, &pli, nullptr, &layout) != VK_SUCCESS) {
		set_err(d, "pipeline layout failed");
		return 0;
	}

	VkGraphicsPipelineCreateInfo gp{};
	gp.sType = VK_STRUCTURE_TYPE_GRAPHICS_PIPELINE_CREATE_INFO;
	gp.stageCount = stage_count;
	gp.pStages = stages;
	gp.pVertexInputState = &vin;
	gp.pInputAssemblyState = &ia;
	gp.pViewportState = &vp;
	gp.pRasterizationState = &rs;
	gp.pMultisampleState = &ms;
	gp.pDepthStencilState = &ds;
	gp.pColorBlendState = &cb;
	gp.pDynamicState = &dsi;
	gp.layout = layout;
	gp.renderPass = d->pass;
	gp.subpass = 0;

	VkPipeline pipe;
	if (vkCreateGraphicsPipelines(d->dev, VK_NULL_HANDLE, 1, &gp, nullptr, &pipe) != VK_SUCCESS) {
		vkDestroyPipelineLayout(d->dev, layout, nullptr);
		set_err(d, "vkCreateGraphicsPipelines failed");
		return 0;
	}
	Pipeline p{};
	p.handle = pipe;
	p.layout = layout;
	p.set_layout = d->set_layout;
	p.push_size = desc.push_size;
	return pool_alloc(d->pipelines, p);
}

extern "C" void
gpu_pipeline_destroy(gpu_device *d, gpu_pipeline id)
{
	Pipeline *p = pool_get(d->pipelines, id);
	if (!p)
		return;
	vkDestroyPipeline(d->dev, p->handle, nullptr);
	vkDestroyPipelineLayout(d->dev, p->layout, nullptr);
	if (p->compute && p->set_layout)
		vkDestroyDescriptorSetLayout(d->dev, p->set_layout, nullptr);
	p->alive = 0;
}

extern "C" gpu_pipeline
gpu_compute_create(gpu_device *d, gpu_shader cs, uint32_t storage_bindings, uint32_t push_size)
{
	Shader *s = pool_get(d->shaders, cs);
	if (!s) {
		set_err(d, "compute: invalid shader handle");
		return 0;
	}
	if (push_size > d->props.limits.maxPushConstantsSize) {
		set_err(d, "compute: push_size превышает maxPushConstantsSize");
		return 0;
	}
	if (storage_bindings == 0)
		storage_bindings = 1;
	if (storage_bindings > MAX_STORAGE) {
		set_err(d, "compute: too many storage bindings");
		return 0;
	}

	// layout под конкретный compute-пайплайн
	// storage 0..N-1 + uniform на N
	std::vector<VkDescriptorSetLayoutBinding> bl(storage_bindings + 1);
	for (uint32_t i = 0; i < storage_bindings; i++) {
		bl[i].binding = i;
		bl[i].descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
		bl[i].descriptorCount = 1;
		bl[i].stageFlags = VK_SHADER_STAGE_COMPUTE_BIT;
	}
	bl[storage_bindings].binding = storage_bindings;
	bl[storage_bindings].descriptorType = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
	bl[storage_bindings].descriptorCount = 1;
	bl[storage_bindings].stageFlags = VK_SHADER_STAGE_COMPUTE_BIT;

	VkDescriptorSetLayoutCreateInfo slci{};
	slci.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO;
	slci.bindingCount = (uint32_t)bl.size();
	slci.pBindings = bl.data();
	VkDescriptorSetLayout set_layout = VK_NULL_HANDLE;
	if (vkCreateDescriptorSetLayout(d->dev, &slci, nullptr, &set_layout) != VK_SUCCESS) {
		set_err(d, "compute set layout failed");
		return 0;
	}

	VkPipelineShaderStageCreateInfo stage{};
	stage.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO;
	stage.stage = VK_SHADER_STAGE_COMPUTE_BIT;
	stage.module = s->mod;
	stage.pName = "main";

	VkPushConstantRange pcr{};
	pcr.stageFlags = VK_SHADER_STAGE_COMPUTE_BIT;
	pcr.offset = 0;
	pcr.size = push_size;

	VkPipelineLayoutCreateInfo pli{};
	pli.sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO;
	pli.setLayoutCount = 1;
	pli.pSetLayouts = &set_layout;
	if (push_size > 0) {
		pli.pushConstantRangeCount = 1;
		pli.pPushConstantRanges = &pcr;
	}
	VkPipelineLayout layout;
	if (vkCreatePipelineLayout(d->dev, &pli, nullptr, &layout) != VK_SUCCESS) {
		vkDestroyDescriptorSetLayout(d->dev, set_layout, nullptr);
		set_err(d, "compute pipeline layout failed");
		return 0;
	}

	VkComputePipelineCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_COMPUTE_PIPELINE_CREATE_INFO;
	ci.stage = stage;
	ci.layout = layout;
	VkPipeline pipe;
	if (vkCreateComputePipelines(d->dev, VK_NULL_HANDLE, 1, &ci, nullptr, &pipe) != VK_SUCCESS) {
		vkDestroyPipelineLayout(d->dev, layout, nullptr);
		vkDestroyDescriptorSetLayout(d->dev, set_layout, nullptr);
		set_err(d, "vkCreateComputePipelines failed");
		return 0;
	}
	Pipeline p{};
	p.handle = pipe;
	p.layout = layout;
	p.set_layout = set_layout;
	p.compute = 1;
	p.storage_bindings = storage_bindings;
	p.push_size = push_size;
	uint32_t id = pool_alloc(d->pipelines, p);
	auto_name(d, VK_OBJECT_TYPE_PIPELINE, (uint64_t)p.handle, "compute", id);
	return id;
}

/* аллоцирует/обновляет compute descriptor set из pending storage-состояния */
/* барьер после compute dispatch: storage-буферы становятся доступны
 * для чтения графикой (vertex/uniform). Без него возможен race на GPU. */
static void
emit_cs_barrier(gpu_device *d, VkCommandBuffer cb)
{
	VkBufferMemoryBarrier barb[8];
	uint32_t n = 0;
	for (int i = 0; i < 8; i++) {
		Buffer *b = pool_get(d->buffers, d->sto_buf[i]);
		if (!b)
			continue;
		barb[n].sType = VK_STRUCTURE_TYPE_BUFFER_MEMORY_BARRIER;
		barb[n].srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
		barb[n].dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
		barb[n].buffer = b->buf;
		barb[n].offset = d->sto_off[i];
		barb[n].size = d->sto_size[i] ? d->sto_size[i] : VK_WHOLE_SIZE;
		barb[n].srcAccessMask = VK_ACCESS_SHADER_WRITE_BIT;
		barb[n].dstAccessMask = VK_ACCESS_VERTEX_ATTRIBUTE_READ_BIT |
		                        VK_ACCESS_UNIFORM_READ_BIT |
		                        VK_ACCESS_SHADER_READ_BIT;
		n++;
	}
	if (n == 0)
		return;
	vkCmdPipelineBarrier(cb,
	    VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
	    VK_PIPELINE_STAGE_VERTEX_INPUT_BIT | VK_PIPELINE_STAGE_VERTEX_SHADER_BIT |
	        VK_PIPELINE_STAGE_FRAGMENT_SHADER_BIT,
	    0, 0, nullptr, n, barb, 0, nullptr);
}

/* ---------- offscreen render targets ---------- */

extern "C" gpu_render_target
gpu_render_target_create(gpu_device *d, uint32_t w, uint32_t h, int format, int depth)
{
	RenderTarget t{};
	t.w = w; t.h = h;

	VkFormat cfmt = to_vk_format(format);
	t.color_fmt = cfmt;
	VkImageCreateInfo ci{};
	ci.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
	ci.imageType = VK_IMAGE_TYPE_2D;
	ci.format = cfmt;
	ci.extent = {w, h, 1};
	ci.mipLevels = 1;
	ci.arrayLayers = 1;
	ci.samples = d->samples;
	ci.tiling = VK_IMAGE_TILING_OPTIMAL;
	ci.usage = VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT | VK_IMAGE_USAGE_SAMPLED_BIT;
	ci.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	if (vmaCreateImage(d->vma, &ci, &ai, &t.color_img, &t.color_alloc, nullptr) != VK_SUCCESS) {
		set_err(d, "target color alloc failed");
		return 0;
	}
	VkImageViewCreateInfo vi{};
	vi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
	vi.image = t.color_img;
	vi.viewType = VK_IMAGE_VIEW_TYPE_2D;
	vi.format = cfmt;
	vi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
	vi.subresourceRange.levelCount = 1;
	vi.subresourceRange.layerCount = 1;
	vkCreateImageView(d->dev, &vi, nullptr, &t.color_view);

	if (depth) {
		VkImageCreateInfo di{};
		di.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
		di.imageType = VK_IMAGE_TYPE_2D;
		di.format = d->depth_fmt;
		di.extent = {w, h, 1};
		di.mipLevels = 1;
		di.arrayLayers = 1;
		di.samples = d->samples;
		di.tiling = VK_IMAGE_TILING_OPTIMAL;
		di.usage = VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT;
		di.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
		if (vmaCreateImage(d->vma, &di, &ai, &t.depth_img, &t.depth_alloc, nullptr) != VK_SUCCESS) {
			set_err(d, "target depth alloc failed");
			vmaDestroyImage(d->vma, t.color_img, t.color_alloc);
			vkDestroyImageView(d->dev, t.color_view, nullptr);
			return 0;
		}
		VkImageViewCreateInfo dvi{};
		dvi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
		dvi.image = t.depth_img;
		dvi.viewType = VK_IMAGE_VIEW_TYPE_2D;
		dvi.format = d->depth_fmt;
		dvi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_DEPTH_BIT;
		dvi.subresourceRange.levelCount = 1;
		dvi.subresourceRange.layerCount = 1;
		vkCreateImageView(d->dev, &dvi, nullptr, &t.depth_view);
	}

	int natt = 1;
	VkAttachmentDescription atts[2]{};
	atts[0].format = cfmt;
	atts[0].samples = d->samples;
	atts[0].loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR;
	atts[0].storeOp = VK_ATTACHMENT_STORE_OP_STORE;
	atts[0].initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	atts[0].finalLayout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	VkAttachmentReference color_ref{0, VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL};
	if (depth) {
		atts[1].format = d->depth_fmt;
		atts[1].samples = d->samples;
		atts[1].loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR;
		atts[1].storeOp = VK_ATTACHMENT_STORE_OP_DONT_CARE;
		atts[1].initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
		atts[1].finalLayout = VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL;
		VkAttachmentReference dr{1, VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL};
		VkSubpassDescription sub{};
		sub.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS;
		sub.colorAttachmentCount = 1;
		sub.pColorAttachments = &color_ref;
		sub.pDepthStencilAttachment = &dr;
		VkSubpassDependency dep{};
		dep.srcSubpass = VK_SUBPASS_EXTERNAL;
		dep.dstSubpass = 0;
		dep.srcStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT | VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
		dep.dstStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT | VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
		dep.dstAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT | VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_WRITE_BIT;
		VkRenderPassCreateInfo rpi{};
		rpi.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO;
		rpi.attachmentCount = 2;
		rpi.pAttachments = atts;
		rpi.subpassCount = 1;
		rpi.pSubpasses = &sub;
		rpi.dependencyCount = 1;
		rpi.pDependencies = &dep;
		vkCreateRenderPass(d->dev, &rpi, nullptr, &t.pass);
		natt = 2;
	} else {
		VkSubpassDescription sub{};
		sub.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS;
		sub.colorAttachmentCount = 1;
		sub.pColorAttachments = &color_ref;
		VkSubpassDependency dep{};
		dep.srcSubpass = VK_SUBPASS_EXTERNAL;
		dep.dstSubpass = 0;
		dep.srcStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
		dep.dstStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
		dep.dstAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT;
		VkRenderPassCreateInfo rpi{};
		rpi.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO;
		rpi.attachmentCount = 1;
		rpi.pAttachments = atts;
		rpi.subpassCount = 1;
		rpi.pSubpasses = &sub;
		rpi.dependencyCount = 1;
		rpi.pDependencies = &dep;
		vkCreateRenderPass(d->dev, &rpi, nullptr, &t.pass);
	}
	(void)natt;

	VkImageView fbatt[2];
	uint32_t fbn = 0;
	fbatt[fbn++] = t.color_view;
	if (depth)
		fbatt[fbn++] = t.depth_view;
	VkFramebufferCreateInfo fbi{};
	fbi.sType = VK_STRUCTURE_TYPE_FRAMEBUFFER_CREATE_INFO;
	fbi.renderPass = t.pass;
	fbi.attachmentCount = fbn;
	fbi.pAttachments = fbatt;
	fbi.width = w;
	fbi.height = h;
	fbi.layers = 1;
	vkCreateFramebuffer(d->dev, &fbi, nullptr, &t.fb);

	return pool_alloc(d->targets, t);
}

extern "C" void
gpu_render_target_destroy(gpu_device *d, gpu_render_target id)
{
	RenderTarget *t = pool_get(d->targets, id);
	if (!t)
		return;
	vkDestroyFramebuffer(d->dev, t->fb, nullptr);
	vkDestroyRenderPass(d->dev, t->pass, nullptr);
	if (t->depth_view) vkDestroyImageView(d->dev, t->depth_view, nullptr);
	if (t->depth_img) vmaDestroyImage(d->vma, t->depth_img, t->depth_alloc);
	vkDestroyImageView(d->dev, t->color_view, nullptr);
	vmaDestroyImage(d->vma, t->color_img, t->color_alloc);
	t->alive = 0;
}

extern "C" gpu_texture
gpu_render_target_color(gpu_device *d, gpu_render_target id)
{
	RenderTarget *t = pool_get(d->targets, id);
	if (!t)
		return 0;
	Texture tex{};
	tex.img = t->color_img;
	tex.view = t->color_view;
	tex.w = t->w; tex.h = t->h; tex.mips = 1;
	tex.fmt = t->color_fmt;
	tex.layout = VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
	return pool_alloc(d->textures, tex);
}

extern "C" gpu_render_target
gpu_depth_target_create(gpu_device *d, uint32_t w, uint32_t h, int format)
{
	RenderTarget t{};
	t.w = w; t.h = h;
	t.color_fmt = VK_FORMAT_UNDEFINED;

	VkFormat dfmt = to_vk_format(format);
	if (dfmt != VK_FORMAT_D32_SFLOAT && dfmt != VK_FORMAT_D24_UNORM_S8_UINT)
		dfmt = d->depth_fmt;
	t.depth_fmt = dfmt;

	VkImageCreateInfo di{};
	di.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO;
	di.imageType = VK_IMAGE_TYPE_2D;
	di.format = dfmt;
	di.extent = {w, h, 1};
	di.mipLevels = 1;
	di.arrayLayers = 1;
	di.samples = VK_SAMPLE_COUNT_1_BIT;
	di.tiling = VK_IMAGE_TILING_OPTIMAL;
	di.usage = VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT | VK_IMAGE_USAGE_SAMPLED_BIT;
	di.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	VmaAllocationCreateInfo ai{};
	ai.usage = VMA_MEMORY_USAGE_AUTO;
	if (vmaCreateImage(d->vma, &di, &ai, &t.depth_img, &t.depth_alloc, nullptr) != VK_SUCCESS) {
		set_err(d, "depth target alloc failed");
		return 0;
	}
	VkImageViewCreateInfo dvi{};
	dvi.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO;
	dvi.image = t.depth_img;
	dvi.viewType = VK_IMAGE_VIEW_TYPE_2D;
	dvi.format = dfmt;
	dvi.subresourceRange.aspectMask = VK_IMAGE_ASPECT_DEPTH_BIT;
	dvi.subresourceRange.levelCount = 1;
	dvi.subresourceRange.layerCount = 1;
	vkCreateImageView(d->dev, &dvi, nullptr, &t.depth_view);

	VkAttachmentDescription att{};
	att.format = dfmt;
	att.samples = VK_SAMPLE_COUNT_1_BIT;
	att.loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR;
	att.storeOp = VK_ATTACHMENT_STORE_OP_STORE;
	att.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
	att.finalLayout = VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL;
	VkAttachmentReference dr{0, VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL};
	VkSubpassDescription sub{};
	sub.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS;
	sub.pDepthStencilAttachment = &dr;
	VkSubpassDependency dep{};
	dep.srcSubpass = VK_SUBPASS_EXTERNAL;
	dep.dstSubpass = 0;
	dep.srcStageMask = VK_PIPELINE_STAGE_EARLY_FRAGMENT_TESTS_BIT;
	dep.dstStageMask = VK_PIPELINE_STAGE_LATE_FRAGMENT_TESTS_BIT;
	dep.dstAccessMask = VK_ACCESS_DEPTH_STENCIL_ATTACHMENT_WRITE_BIT;
	VkRenderPassCreateInfo rpi{};
	rpi.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO;
	rpi.attachmentCount = 1;
	rpi.pAttachments = &att;
	rpi.subpassCount = 1;
	rpi.pSubpasses = &sub;
	rpi.dependencyCount = 1;
	rpi.pDependencies = &dep;
	vkCreateRenderPass(d->dev, &rpi, nullptr, &t.pass);

	VkFramebufferCreateInfo fbi{};
	fbi.sType = VK_STRUCTURE_TYPE_FRAMEBUFFER_CREATE_INFO;
	fbi.renderPass = t.pass;
	fbi.attachmentCount = 1;
	fbi.pAttachments = &t.depth_view;
	fbi.width = w;
	fbi.height = h;
	fbi.layers = 1;
	vkCreateFramebuffer(d->dev, &fbi, nullptr, &t.fb);

	return pool_alloc(d->targets, t);
}

extern "C" gpu_texture
gpu_render_target_depth(gpu_device *d, gpu_render_target id)
{
	RenderTarget *t = pool_get(d->targets, id);
	if (!t || !t->depth_img)
		return 0;
	Texture tex{};
	tex.img = t->depth_img;
	tex.view = t->depth_view;
	tex.w = t->w; tex.h = t->h; tex.mips = 1;
	tex.fmt = t->depth_fmt;
	tex.layout = VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL;
	return pool_alloc(d->textures, tex);
}

static VkDescriptorSet
bind_compute(gpu_device *d)
{
	Pipeline *pl = pool_get(d->pipelines, d->cur_pipeline);
	if (!pl || !pl->compute)
		return VK_NULL_HANDLE;
	uint32_t N = pl->storage_bindings;
	if (N == 0)
		N = 1;
	uint32_t total = N + 1;

	VkDescriptorSetAllocateInfo ai{};
	ai.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO;
	ai.descriptorPool = d->desc_pool;
	ai.descriptorSetCount = 1;
	ai.pSetLayouts = &pl->set_layout;
	VkDescriptorSet set;
	if (vkAllocateDescriptorSets(d->dev, &ai, &set) != VK_SUCCESS)
		return VK_NULL_HANDLE;

	std::vector<VkWriteDescriptorSet> writes(total);
	std::vector<VkDescriptorBufferInfo> bi(total);
	uint32_t n = 0;
	for (uint32_t i = 0; i < N; i++) {
		gpu_buffer bid = d->sto_buf[i];
		Buffer *b = pool_get(d->buffers, bid ? bid : d->dummy_ssbo);
		if (!b)
			b = pool_get(d->buffers, d->dummy_ssbo);
		bi[n].buffer = b ? b->buf : VK_NULL_HANDLE;
		bi[n].offset = bid ? d->sto_off[i] : 0;
		bi[n].range = bid ? (d->sto_size[i] ? d->sto_size[i] : VK_WHOLE_SIZE) : VK_WHOLE_SIZE;
		writes[n].sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET;
		writes[n].dstSet = set;
		writes[n].dstBinding = i;
		writes[n].descriptorCount = 1;
		writes[n].descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
		writes[n].pBufferInfo = &bi[n];
		n++;
	}
	// uniform на N
	gpu_buffer ubid = d->uni_buf;
	Buffer *ub = pool_get(d->buffers, ubid ? ubid : d->dummy_ubo);
	if (!ub)
		ub = pool_get(d->buffers, d->dummy_ubo);
	bi[n].buffer = ub ? ub->buf : VK_NULL_HANDLE;
	bi[n].offset = ubid ? d->uni_off : 0;
	bi[n].range = ubid ? (d->uni_size ? d->uni_size : VK_WHOLE_SIZE) : VK_WHOLE_SIZE;
	writes[n].sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET;
	writes[n].dstSet = set;
	writes[n].dstBinding = N;
	writes[n].descriptorCount = 1;
	writes[n].descriptorType = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
	writes[n].pBufferInfo = &bi[n];
	n++;
	vkUpdateDescriptorSets(d->dev, n, writes.data(), 0, nullptr);
	return set;
}

/* ---------- жизненный цикл устройства ---------- */

static int
create_dummies(gpu_device *d)
{
	d->dummy_tex = gpu_texture_create(d, 1, 1, GPU_FMT_RGBA8_UNORM, 1);
	if (!d->dummy_tex)
		return GPU_ERR_RESOURCE;
	uint32_t white = 0xffffffff;
	gpu_texture_upload(d, d->dummy_tex, &white, 4);
	d->dummy_sampler = gpu_sampler_create(d, 1, 1, 1, 0, 0);
	if (!d->dummy_sampler)
		return GPU_ERR_RESOURCE;
	d->dummy_ubo = gpu_buffer_create(d, 256, GPU_BUF_UNIFORM, GPU_MEM_CPU_TO_GPU);
	if (!d->dummy_ubo)
		return GPU_ERR_RESOURCE;
	d->dummy_ssbo = gpu_buffer_create(d, 256, GPU_BUF_STORAGE, GPU_MEM_CPU_TO_GPU);
	if (!d->dummy_ssbo)
		return GPU_ERR_RESOURCE;
	return GPU_OK;
}

extern "C" gpu_device *
gpu_create(struct gpu_config cfg, int *err)
{
	int rc;
	gpu_device *d = new gpu_device();
	memset(&d->err, 0, sizeof(d->err));
	d->clear[0] = 0.0f; d->clear[1] = 0.0f; d->clear[2] = 0.0f; d->clear[3] = 1.0f;
	d->clear_depth = 1.0f;
	d->vsync = cfg.vsync;
	d->want_msaa = cfg.msaa < 1 ? 1 : cfg.msaa;

	if (!glfwInit()) {
		set_err(d, "glfwInit failed");
		if (err) *err = GPU_ERR_INIT;
		delete d;
		return nullptr;
	}
	if (!glfwVulkanSupported()) {
		set_err(d, "Vulkan not supported by GLFW loader");
		if (err) *err = GPU_ERR_INIT;
		delete d;
		return nullptr;
	}
	glfwWindowHint(GLFW_CLIENT_API, GLFW_NO_API);
	d->win = glfwCreateWindow(cfg.width, cfg.height,
	    cfg.title ? cfg.title : "vulcgo", nullptr, nullptr);
	if (!d->win) {
		set_err(d, "glfwCreateWindow failed");
		if (err) *err = GPU_ERR_WINDOW;
		delete d;
		return nullptr;
	}
	glfwSetWindowUserPointer(d->win, d);
	glfwSetFramebufferSizeCallback(d->win, fb_resize_cb);
	glfwSetKeyCallback(d->win, key_cb);
	glfwSetCursorPosCallback(d->win, mouse_pos_cb);
	glfwSetMouseButtonCallback(d->win, mouse_btn_cb);
	glfwSetScrollCallback(d->win, scroll_cb);

	if ((rc = create_instance(d, cfg.validation)) != GPU_OK) goto fail;
	if (cfg.validation)
		setup_debug(d);
	if (glfwCreateWindowSurface(d->inst, d->win, nullptr, &d->surf) != VK_SUCCESS) {
		set_err(d, "glfwCreateWindowSurface failed");
		rc = GPU_ERR_SURFACE;
		goto fail;
	}
	if ((rc = pick_device(d)) != GPU_OK) goto fail;
	d->samples = max_samples(d->phys, d->want_msaa);
	if ((rc = create_device(d)) != GPU_OK) goto fail;
	if ((rc = create_allocator(d)) != GPU_OK) goto fail;
	if ((rc = create_swapchain(d)) != GPU_OK) goto fail;
	if ((rc = create_targets(d)) != GPU_OK) goto fail;
	if ((rc = create_render_pass(d)) != GPU_OK) goto fail;
	if ((rc = create_framebuffers(d)) != GPU_OK) goto fail;
	if ((rc = create_commands_sync(d)) != GPU_OK) goto fail;
	if ((rc = create_set_layout(d)) != GPU_OK) goto fail;
	// layout создаётся в gpu_compute_create под пайплайн

	d->shaderc = shaderc_compiler_initialize();
	if (!d->shaderc) {
		set_err(d, "shaderc_compiler_initialize failed");
		rc = GPU_ERR_SHADER;
		goto fail;
	}
	if ((rc = create_dummies(d)) != GPU_OK) goto fail;

	if (err) *err = GPU_OK;
	return d;

fail:
	if (err) *err = rc;
	/* оставляем частично созданный d, чтобы вызвать gpu_last_error, затем gpu_destroy */
	return d->dev ? (gpu_destroy(d), nullptr) : (delete d, nullptr);
}

extern "C" const char *
gpu_last_error(gpu_device *d)
{
	return d ? d->err : "null device";
}

extern "C" void
gpu_destroy(gpu_device *d)
{
	if (!d)
		return;
	if (d->dev)
		vkDeviceWaitIdle(d->dev);

	for (auto &b : d->buffers)
		if (b.alive) vmaDestroyBuffer(d->vma, b.buf, b.alloc);
	for (auto &t : d->textures)
		if (t.alive) { vkDestroyImageView(d->dev, t.view, nullptr); vmaDestroyImage(d->vma, t.img, t.alloc); }
	for (auto &s : d->samplers)
		if (s.alive) vkDestroySampler(d->dev, s.handle, nullptr);
	for (auto &s : d->shaders)
		if (s.alive) vkDestroyShaderModule(d->dev, s.mod, nullptr);
	for (auto &p : d->pipelines)
		if (p.alive) { vkDestroyPipeline(d->dev, p.handle, nullptr); vkDestroyPipelineLayout(d->dev, p.layout, nullptr); }
	for (auto &t : d->targets)
		if (t.alive) {
			vkDestroyFramebuffer(d->dev, t.fb, nullptr);
			vkDestroyRenderPass(d->dev, t.pass, nullptr);
			if (t.depth_view) vkDestroyImageView(d->dev, t.depth_view, nullptr);
			if (t.depth_img) vmaDestroyImage(d->vma, t.depth_img, t.depth_alloc);
			vkDestroyImageView(d->dev, t.color_view, nullptr);
			vmaDestroyImage(d->vma, t.color_img, t.color_alloc);
		}

	if (d->shaderc)
		shaderc_compiler_release(d->shaderc);
	if (d->set_layout)
		vkDestroyDescriptorSetLayout(d->dev, d->set_layout, nullptr);
	if (d->desc_pool)
		vkDestroyDescriptorPool(d->dev, d->desc_pool, nullptr);

	for (uint32_t i = 0; i < MAX_FRAMES; i++) {
		if (d->avail[i]) vkDestroySemaphore(d->dev, d->avail[i], nullptr);
		if (d->in_flight[i]) vkDestroyFence(d->dev, d->in_flight[i], nullptr);
	}
	for (uint32_t i = 0; i < MAX_IMAGES; i++)
		if (d->done[i]) vkDestroySemaphore(d->dev, d->done[i], nullptr);

	destroy_swapchain(d);
	if (d->pool)
		vkDestroyCommandPool(d->dev, d->pool, nullptr);
	if (d->vma)
		vmaDestroyAllocator(d->vma);
	if (d->dev)
		vkDestroyDevice(d->dev, nullptr);
	if (d->surf)
		vkDestroySurfaceKHR(d->inst, d->surf, nullptr);
	if (d->dbg) {
		auto f = (PFN_vkDestroyDebugUtilsMessengerEXT)
		    vkGetInstanceProcAddr(d->inst, "vkDestroyDebugUtilsMessengerEXT");
		if (f) f(d->inst, d->dbg, nullptr);
	}
	if (d->inst)
		vkDestroyInstance(d->inst, nullptr);
	if (d->win)
		glfwDestroyWindow(d->win);
	glfwTerminate();
	delete d;
}

/* ---------- окно ---------- */

extern "C" int
gpu_should_close(gpu_device *d)
{
	return glfwWindowShouldClose(d->win);
}

extern "C" void
gpu_poll(void)
{
	glfwPollEvents();
}

extern "C" void
gpu_framebuffer_size(gpu_device *d, int *w, int *h)
{
	glfwGetFramebufferSize(d->win, w, h);
}

extern "C" double
gpu_time(void)
{
	return glfwGetTime();
}

extern "C" int
gpu_key_down(gpu_device *d, int key)
{
	if (key < 0 || key >= 512)
		return 0;
	return d->keys[key];
}

extern "C" void
gpu_mouse_pos(gpu_device *d, double *x, double *y)
{
	if (x) *x = d->mouse_x;
	if (y) *y = d->mouse_y;
}

extern "C" int
gpu_mouse_down(gpu_device *d, int button)
{
	if (button < 0 || button >= 8)
		return 0;
	return d->mouse_btn[button];
}

extern "C" double
gpu_mouse_wheel(gpu_device *d)
{
	double w = d->wheel;
	d->wheel = 0;
	return w;
}

extern "C" void
gpu_set_input_mode(gpu_device *d, int mode, int value)
{
	glfwSetInputMode(d->win, mode, value);
}

extern "C" void
gpu_get_limits(gpu_device *d, struct gpu_limits *out)
{
	if (!out)
		return;
	const VkPhysicalDeviceLimits &l = d->props.limits;
	out->max_push_constants_size = l.maxPushConstantsSize;
	out->max_image_dimension_2d = l.maxImageDimension2D;
	out->max_color_attachments = l.maxColorAttachments;
	out->max_vertex_attributes = l.maxVertexInputAttributes;
	out->max_vertex_bindings = l.maxVertexInputBindings;
	out->max_uniform_buffer_size = l.maxUniformBufferRange;
	out->min_uniform_buffer_offset_alignment =
	    (uint32_t)l.minUniformBufferOffsetAlignment;
	out->max_sampler_anisotropy =
	    (uint32_t)l.maxSamplerAnisotropy;
	uint32_t ms = 1;
	if (d->props.limits.framebufferColorSampleCounts & VK_SAMPLE_COUNT_8_BIT)
		ms = 8;
	else if (d->props.limits.framebufferColorSampleCounts & VK_SAMPLE_COUNT_4_BIT)
		ms = 4;
	else if (d->props.limits.framebufferColorSampleCounts & VK_SAMPLE_COUNT_2_BIT)
		ms = 2;
	out->max_msaa_samples = ms;
}

extern "C" void
gpu_set_clear(gpu_device *d, float r, float g, float b, float a)
{
	d->clear[0] = r; d->clear[1] = g; d->clear[2] = b; d->clear[3] = a;
}

extern "C" void
gpu_set_clear_depth(gpu_device *d, float depth)
{
	d->clear_depth = depth;
}

extern "C" void
gpu_set_object_name(gpu_device *d, uint32_t type, uint64_t handle, const char *name)
{
	if (!d->dev || !name)
		return;
	PFN_vkSetDebugUtilsObjectNameEXT f =
	    (PFN_vkSetDebugUtilsObjectNameEXT)vkGetInstanceProcAddr(d->inst,
	        "vkSetDebugUtilsObjectNameEXT");
	if (!f)
		return;
	VkDebugUtilsObjectNameInfoEXT ni{};
	ni.sType = VK_STRUCTURE_TYPE_DEBUG_UTILS_OBJECT_NAME_INFO_EXT;
	ni.objectType = (VkObjectType)type;
	ni.objectHandle = handle;
	ni.pObjectName = name;
	f(d->dev, &ni);
}

/* авто-имя ресурса для профайлера: "<kind>#<id>" */
static void
auto_name(gpu_device *d, uint32_t type, uint64_t handle, const char *kind, uint32_t id)
{
	char buf[32];
	snprintf(buf, sizeof(buf), "%s#%u", kind, id);
	gpu_set_object_name(d, type, handle, buf);
}

extern "C" void
gpu_wait_idle(gpu_device *d)
{
	if (d && d->dev)
		vkDeviceWaitIdle(d->dev);
}

/* ---------- кадр ---------- */

static void
 begin_pass_target(gpu_device *d, VkCommandBuffer cb, RenderTarget *t)
{
	VkRenderPass pass;
	VkFramebuffer fb;
	uint32_t w, h;
	if (t) {
		pass = t->pass;
		fb = t->fb;
		w = t->w;
		h = t->h;
	} else {
		pass = d->pass;
		fb = d->fbs[d->cur_image];
		w = d->extent.width;
		h = d->extent.height;
	}

	VkClearValue clears[2];
	clears[0].color = {{d->clear[0], d->clear[1], d->clear[2], d->clear[3]}};
	clears[1].depthStencil = {d->clear_depth, 0};

	VkRenderPassBeginInfo rp{};
	rp.sType = VK_STRUCTURE_TYPE_RENDER_PASS_BEGIN_INFO;
	rp.renderPass = pass;
	rp.framebuffer = fb;
	rp.renderArea.extent = {w, h};
	rp.clearValueCount = 2;
	rp.pClearValues = clears;
	vkCmdBeginRenderPass(cb, &rp, VK_SUBPASS_CONTENTS_INLINE);

	VkViewport vp{};
	vp.width = (float)w;
	vp.height = (float)h;
	vp.maxDepth = 1.0f;
	vkCmdSetViewport(cb, 0, 1, &vp);
	VkRect2D sc{};
	sc.extent = {w, h};
	vkCmdSetScissor(cb, 0, 1, &sc);
	d->in_renderpass = 1;
}

static void
begin_pass(gpu_device *d, VkCommandBuffer cb)
{
	begin_pass_target(d, cb, nullptr);
}

extern "C" int
 gpu_begin_frame_ex(gpu_device *d, int auto_pass)
{
	if (!d || !d->dev)
		return GPU_ERR_INIT;
	vkWaitForFences(d->dev, 1, &d->in_flight[d->frame], VK_TRUE, UINT64_MAX);

	VkResult r = vkAcquireNextImageKHR(d->dev, d->swap, UINT64_MAX,
	    d->avail[d->frame], VK_NULL_HANDLE, &d->cur_image);
	if (r == VK_ERROR_OUT_OF_DATE_KHR) {
		int rc = recreate_swapchain(d);
		if (rc != GPU_OK)
			return rc;
		return gpu_begin_frame_ex(d, auto_pass);
	}
	if (r != VK_SUCCESS && r != VK_SUBOPTIMAL_KHR) {
		set_err(d, "vkAcquireNextImageKHR failed");
		return GPU_ERR_SUBMIT;
	}
	vkResetFences(d->dev, 1, &d->in_flight[d->frame]);

	vkResetDescriptorPool(d->dev, d->desc_pool, 0);

	VkCommandBuffer cb = d->cmd[d->frame];
	vkResetCommandBuffer(cb, 0);
	VkCommandBufferBeginInfo bi{};
	bi.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO;
	vkBeginCommandBuffer(cb, &bi);

	if (auto_pass)
		begin_pass(d, cb);

	/* сброс executor-состояния */
	d->cur_layout = VK_NULL_HANDLE;
	d->cur_push = 0;
	d->uni_buf = 0;
	d->uni_off = 0;
	d->uni_size = 0;
	d->cs_dirty = 0;
	d->joint_buf = 0;
	for (int i = 0; i < 8; i++) {
		d->tex_bind[i] = 0;
		d->smp_bind[i] = 0;
		d->sto_buf[i] = 0;
		d->sto_off[i] = 0;
		d->sto_size[i] = 0;
	}
	return GPU_OK;
}

/* аллоцирует и обновляет descriptor set из текущего pending-состояния */
static VkDescriptorSet
 bind_descriptors(gpu_device *d, VkCommandBuffer cb)
{
	VkDescriptorSetAllocateInfo ai{};
	ai.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO;
	ai.descriptorPool = d->desc_pool;
	ai.descriptorSetCount = 1;
	ai.pSetLayouts = &d->set_layout;
	VkDescriptorSet set;
	if (vkAllocateDescriptorSets(d->dev, &ai, &set) != VK_SUCCESS)
		return VK_NULL_HANDLE;

	VkWriteDescriptorSet writes[1 + MAX_TEX_BIND]{};
	VkDescriptorBufferInfo bi{};
	VkDescriptorImageInfo ii[MAX_TEX_BIND]{};
	uint32_t n = 0;

	Buffer *ub = pool_get(d->buffers, d->uni_buf ? d->uni_buf : d->dummy_ubo);
	bi.buffer = ub->buf;
	bi.offset = d->uni_buf ? d->uni_off : 0;
	bi.range = d->uni_buf ? d->uni_size : VK_WHOLE_SIZE;
	writes[n].sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET;
	writes[n].dstSet = set;
	writes[n].dstBinding = 0;
	writes[n].descriptorCount = 1;
	writes[n].descriptorType = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
	writes[n].pBufferInfo = &bi;
	n++;

	for (uint32_t i = 0; i < MAX_TEX_BIND; i++) {
		Texture *t = pool_get(d->textures, d->tex_bind[i] ? d->tex_bind[i] : d->dummy_tex);
		Sampler *s = pool_get(d->samplers, d->smp_bind[i] ? d->smp_bind[i] : d->dummy_sampler);
		ii[i].imageLayout = t->is_depth ? VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL
		                                : VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
		ii[i].imageView = t->view;
		ii[i].sampler = s->handle;
		writes[n].sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET;
		writes[n].dstSet = set;
		writes[n].dstBinding = 1 + i;
		writes[n].descriptorCount = 1;
		writes[n].descriptorType = VK_DESCRIPTOR_TYPE_COMBINED_IMAGE_SAMPLER;
		writes[n].pImageInfo = &ii[i];
		n++;
	}

	/* binding 9: storage для skinning, только если привязан */
	if (d->joint_buf) {
		Buffer *jb = pool_get(d->buffers, d->joint_buf);
		if (jb) {
			VkDescriptorBufferInfo jbi{};
			jbi.buffer = jb->buf;
			jbi.offset = 0;
			jbi.range = VK_WHOLE_SIZE;
			writes[n].sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET;
			writes[n].dstSet = set;
			writes[n].dstBinding = 9;
			writes[n].descriptorCount = 1;
			writes[n].descriptorType = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
			writes[n].pBufferInfo = &jbi;
			n++;
		}
	}
	vkUpdateDescriptorSets(d->dev, n, writes, 0, nullptr);
	return set;
}

extern "C" int
 gpu_submit(gpu_device *d, const void *cmd, uint64_t len, const void *data, uint64_t data_len)
{
	if (!d || !d->dev)
		return GPU_ERR_DEVICE;
	VkCommandBuffer cb = d->cmd[d->frame];
	if (!cb)
		return GPU_ERR_DEVICE;
	const uint8_t *p = (const uint8_t *)cmd;
	const uint8_t *end = p + len;
	const uint8_t *blob = (const uint8_t *)data;

	while (p < end) {
		uint32_t op = *(const uint32_t *)p;
		switch (op) {
		case CMD_BIND_PIPELINE: {
			auto *c = (const cmd_bind_pipeline *)p;
			Pipeline *pl = pool_get(d->pipelines, c->pipeline);
			if (pl) {
				VkPipelineBindPoint bp = pl->compute
				    ? VK_PIPELINE_BIND_POINT_COMPUTE
				    : VK_PIPELINE_BIND_POINT_GRAPHICS;
				vkCmdBindPipeline(cb, bp, pl->handle);
				d->cur_layout = pl->layout;
				d->cur_push = pl->push_size;
				d->cur_pipeline = c->pipeline;
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_VERTEX: {
			auto *c = (const cmd_bind_vertex *)p;
			Buffer *b = pool_get(d->buffers, c->buffer);
			if (b) {
				uint32_t slot = c->slot < 2 ? c->slot : 0;
				VkDeviceSize off = c->offset;
				vkCmdBindVertexBuffers(cb, slot, 1, &b->buf, &off);
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_INDEX: {
			auto *c = (const cmd_bind_index *)p;
			Buffer *b = pool_get(d->buffers, c->buffer);
			if (b)
				vkCmdBindIndexBuffer(cb, b->buf, c->offset,
				    c->wide ? VK_INDEX_TYPE_UINT32 : VK_INDEX_TYPE_UINT16);
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_TEXTURE: {
			auto *c = (const cmd_bind_texture *)p;
			if (c->binding < 8) {
				d->tex_bind[c->binding] = c->texture;
				d->smp_bind[c->binding] = c->sampler;
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_UNIFORM: {
			auto *c = (const cmd_bind_uniform *)p;
			d->uni_buf = c->buffer;
			d->uni_off = c->offset;
			d->uni_size = c->size;
			p += sizeof(*c);
			break;
		}
		case CMD_PUSH_CONSTANTS: {
			auto *c = (const cmd_push *)p;
			if (d->cur_layout && blob && c->data_off + c->size <= data_len)
				vkCmdPushConstants(cb, d->cur_layout,
				    VK_SHADER_STAGE_VERTEX_BIT | VK_SHADER_STAGE_FRAGMENT_BIT,
				    c->offset, c->size, blob + c->data_off);
			p += sizeof(*c);
			break;
		}
		case CMD_SET_VIEWPORT: {
			auto *c = (const cmd_viewport *)p;
			VkViewport vp{};
			vp.x = c->x; vp.y = c->y;
			vp.width = c->w; vp.height = c->h;
			vp.minDepth = c->min_depth; vp.maxDepth = c->max_depth;
			vkCmdSetViewport(cb, 0, 1, &vp);
			p += sizeof(*c);
			break;
		}
		case CMD_SET_SCISSOR: {
			auto *c = (const cmd_scissor *)p;
			VkRect2D sc{};
			sc.offset = {c->x, c->y};
			sc.extent = {c->w, c->h};
			vkCmdSetScissor(cb, 0, 1, &sc);
			p += sizeof(*c);
			break;
		}
		case CMD_DRAW: {
			auto *c = (const cmd_draw *)p;
			if (d->cs_dirty) {
				emit_cs_barrier(d, cb);
				d->cs_dirty = 0;
			}
			if (d->cur_layout) {
				VkDescriptorSet set = bind_descriptors(d, cb);
				if (set)
					vkCmdBindDescriptorSets(cb, VK_PIPELINE_BIND_POINT_GRAPHICS,
					    d->cur_layout, 0, 1, &set, 0, nullptr);
			}
			vkCmdDraw(cb, c->vertex_count, c->instance_count,
			    c->first_vertex, c->first_instance);
			p += sizeof(*c);
			break;
		}
		case CMD_DRAW_INDEXED: {
			auto *c = (const cmd_draw_indexed *)p;
			if (d->cs_dirty) {
				emit_cs_barrier(d, cb);
				d->cs_dirty = 0;
			}
			if (d->cur_layout) {
				VkDescriptorSet set = bind_descriptors(d, cb);
				if (set)
					vkCmdBindDescriptorSets(cb, VK_PIPELINE_BIND_POINT_GRAPHICS,
					    d->cur_layout, 0, 1, &set, 0, nullptr);
			}
			vkCmdDrawIndexed(cb, c->index_count, c->instance_count,
			    c->first_index, c->vertex_offset, c->first_instance);
			p += sizeof(*c);
			break;
		}
		case CMD_BEGIN_COMPUTE: {
			if (d->in_renderpass) {
				vkCmdEndRenderPass(cb);
				d->in_renderpass = 0;
			}
			p += sizeof(struct cmd_begin_compute);
			break;
		}
		case CMD_BEGIN_PASS: {
			struct cmd_begin_pass *c = (struct cmd_begin_pass *)p;
			if (!d->in_renderpass) {
				if (c->target)
					begin_pass_target(d, cb, pool_get(d->targets, c->target));
				else
					begin_pass(d, cb);
			}
			p += sizeof(struct cmd_begin_pass);
			break;
		}
		case CMD_END_PASS: {
			if (d->in_renderpass) {
				vkCmdEndRenderPass(cb);
				d->in_renderpass = 0;
			}
			p += sizeof(struct cmd_begin_pass);
			break;
		}
		case CMD_TEXTURE_BARRIER: {
			auto *c = (const cmd_texture_barrier *)p;
			Texture *t = pool_get(d->textures, c->texture);
			if (t) {
				VkImageLayout from = tex_layout(c->from);
				VkImageLayout to = tex_layout(c->to);
				if (from != to) {
					VkImageMemoryBarrier bar{};
					bar.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER;
					bar.oldLayout = from;
					bar.newLayout = to;
					bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
					bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
					bar.image = t->img;
					bar.subresourceRange.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT;
					bar.subresourceRange.levelCount = t->mips;
					bar.subresourceRange.layerCount = 1;
					bar.srcAccessMask = tex_access(from);
					bar.dstAccessMask = tex_access(to);
					// при переходе в shader read добавляем видимость записи color
					VkPipelineStageFlags srcStage = tex_stage(from);
					VkPipelineStageFlags dstStage = tex_stage(to);
					if (to == VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL) {
						srcStage |= VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
						bar.srcAccessMask |= VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT;
					}
					vkCmdPipelineBarrier(cb, srcStage, dstStage,
					    0, 0, nullptr, 0, nullptr, 1, &bar);
					t->layout = to;
				}
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BUFFER_BARRIER: {
			auto *c = (const cmd_buffer_barrier *)p;
			Buffer *b = pool_get(d->buffers, c->buffer);
			if (b) {
				VkAccessFlags src = 0, dst = 0;
				if (c->src_access & 1) src |= VK_ACCESS_SHADER_WRITE_BIT;
				if (c->src_access & 2) src |= VK_ACCESS_VERTEX_ATTRIBUTE_READ_BIT;
				if (c->src_access & 4) src |= VK_ACCESS_UNIFORM_READ_BIT;
				if (c->dst_access & 1) dst |= VK_ACCESS_SHADER_READ_BIT;
				if (c->dst_access & 2) dst |= VK_ACCESS_VERTEX_ATTRIBUTE_READ_BIT;
				if (c->dst_access & 4) dst |= VK_ACCESS_UNIFORM_READ_BIT;
				VkPipelineStageFlags srcs = 0, dsts = 0;
				if (c->src_access & 1) srcs |= VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT;
				if (c->src_access & (2|4)) srcs |= VK_PIPELINE_STAGE_VERTEX_INPUT_BIT | VK_PIPELINE_STAGE_VERTEX_SHADER_BIT;
				if (c->dst_access & 1) dsts |= VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT;
				if (c->dst_access & (2|4)) dsts |= VK_PIPELINE_STAGE_VERTEX_INPUT_BIT | VK_PIPELINE_STAGE_VERTEX_SHADER_BIT;
				VkBufferMemoryBarrier bar{};
				bar.sType = VK_STRUCTURE_TYPE_BUFFER_MEMORY_BARRIER;
				bar.srcAccessMask = src;
				bar.dstAccessMask = dst;
				bar.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
				bar.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED;
				bar.buffer = b->buf;
				bar.offset = 0;
				bar.size = VK_WHOLE_SIZE;
				vkCmdPipelineBarrier(cb, srcs, dsts, 0, 0, nullptr, 1, &bar, 0, nullptr);
				if (c->src_access & 1) {
					// барьер после storage записи сбросил cs_dirty
					d->cs_dirty = 0;
				}
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_STORAGE: {
			auto *c = (const cmd_bind_storage *)p;
			if (c->binding < 8) {
				d->sto_buf[c->binding] = c->buffer;
				d->sto_off[c->binding] = c->offset;
				d->sto_size[c->binding] = c->size;
			}
			p += sizeof(*c);
			break;
		}
		case CMD_BIND_JOINTS: {
			auto *c = (const cmd_bind_joints *)p;
			d->joint_buf = c->buffer;
			p += sizeof(*c);
			break;
		}
		case CMD_DISPATCH: {
			auto *c = (const cmd_dispatch *)p;
			if (d->in_renderpass) {
				vkCmdEndRenderPass(cb);
				d->in_renderpass = 0;
			}
			if (d->cur_layout) {
				VkDescriptorSet set = bind_compute(d);
				if (set)
					vkCmdBindDescriptorSets(cb, VK_PIPELINE_BIND_POINT_COMPUTE,
					    d->cur_layout, 0, 1, &set, 0, nullptr);
			}
			vkCmdDispatch(cb, c->groups_x, c->groups_y, c->groups_z);
			d->cs_dirty = 1;
			p += sizeof(*c);
			break;
		}
		default:
			set_err(d, "gpu_submit: unknown command opcode");
			return GPU_ERR_SUBMIT;
		}
	}
	return GPU_OK;
}

extern "C" int
gpu_end_frame(gpu_device *d)
{
	VkCommandBuffer cb = d->cmd[d->frame];
	if (d->in_renderpass) {
		vkCmdEndRenderPass(cb);
		d->in_renderpass = 0;
	}
	if (vkEndCommandBuffer(cb) != VK_SUCCESS) {
		set_err(d, "vkEndCommandBuffer failed");
		return GPU_ERR_SUBMIT;
	}

	VkPipelineStageFlags wait_stage = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
	VkSubmitInfo si{};
	si.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO;
	si.waitSemaphoreCount = 1;
	si.pWaitSemaphores = &d->avail[d->frame];
	si.pWaitDstStageMask = &wait_stage;
	si.commandBufferCount = 1;
	si.pCommandBuffers = &cb;
	si.signalSemaphoreCount = 1;
	si.pSignalSemaphores = &d->done[d->cur_image];
	if (vkQueueSubmit(d->gfx_queue, 1, &si, d->in_flight[d->frame]) != VK_SUCCESS) {
		set_err(d, "vkQueueSubmit failed");
		return GPU_ERR_SUBMIT;
	}

	VkPresentInfoKHR pi{};
	pi.sType = VK_STRUCTURE_TYPE_PRESENT_INFO_KHR;
	pi.waitSemaphoreCount = 1;
	pi.pWaitSemaphores = &d->done[d->cur_image];
	pi.swapchainCount = 1;
	pi.pSwapchains = &d->swap;
	pi.pImageIndices = &d->cur_image;
	VkResult r = vkQueuePresentKHR(d->present_queue, &pi);
	if (r == VK_ERROR_OUT_OF_DATE_KHR || r == VK_SUBOPTIMAL_KHR || d->resize_pending) {
		recreate_swapchain(d);
	} else if (r != VK_SUCCESS) {
		set_err(d, "vkQueuePresentKHR failed");
		return GPU_ERR_SUBMIT;
	}
	d->frame = (d->frame + 1) % MAX_FRAMES;
	return GPU_OK;
}
