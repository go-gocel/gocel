package read

import (
	"encoding/base64"
	"fmt"
	"github.com/go-gocel/gocel/internal/model"
	"net/http"
	"os"

	"github.com/go-gocel/gocel/internal/tools/utils"
)

// maxImageBytes bounds what a read may inline. Providers reject oversized
// image parts themselves; failing here with the size and a next step is
// honest, while silently dropping the attachment would make the model claim
// it saw an image it never received.
//
// minImageSniff is the prefix Go's content sniffer needs.
//
// Reference: pi's built-in read loads images as attachments
// (core/tools/read.js) and resizes them to the model's input limits. gocel
// cannot resize without an image codec dependency, so it inlines the original
// bytes and bounds them instead.
//
// maxImageBytes 限制一次读取可内联的图片大小。read 工具自己会拒绝过大的图片
// 片段；在此处带大小与下一步提示失败是诚实的，而静默丢弃附件会让模型声称
// 看到了从未收到的图片。
//
// minImageSniff 是 Go 内容嗅探所需的前缀长度。
//
// 参考：pi 的内置 read 把图片作为附件载入（core/tools/read.js），并按模型
// 输入上限缩放。gocel 不引入图片编解码依赖就无法缩放，故内联原始字节并设上限。
const (
	maxImageBytes = 5 << 20
	minImageSniff = 512
)

// imageMIME sniffs the file's first bytes and returns its image MIME type, or
// "" when the content is not one of the formats providers accept inline
// (png/jpeg/gif/webp/bmp). Sniffing (rather than trusting the extension)
// keeps a misleading name from being sent as an image while a real image
// without one is still recognized — the same reason pi sniffs
// (detectSupportedImageMimeTypeFromFile) instead of matching extensions.
//
// imageMIME 嗅探文件前若干字节，返回 provider 可内联的图片 MIME 类型
// （png/jpeg/gif/webp/bmp）；其他内容返回 ""。嗅探（而非信任扩展名）可避免把
// 误导性名称当作图片发送，同时仍能识别没有扩展名的真实图片——这也是 pi 用嗅探
// （detectSupportedImageMimeTypeFromFile）而不是匹配扩展名的原因。
func imageMIME(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, minImageSniff)
	n, _ := f.Read(buf)
	// Only the formats providers accept inline. Anything else (SVG, TIFF, ICO…)
	// stays on the text path: an unsupported image type would otherwise be
	// attached and rejected by the provider, far from the call that caused it.
	//
	// 仅限 provider 接受内联的格式。其他格式（SVG、TIFF、ICO…）留在文本路径：
	// 不受支持的图片类型若被附加，会由 provider 在远离起因处拒绝。
	mime := http.DetectContentType(buf[:n])
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp":
		return mime
	}
	return ""
}

// readImage inlines the image as a multimodal content part and returns the
// text half the model sees alongside it.
//
// readImage 把图片内联为多模态内容片段，并返回与它一同发送给模型的文本部分。
func readImage(path, mime string) (string, []model.ContentPart, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, fmt.Errorf("read: %w", err)
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("read: %q is a directory, not an image", path)
	}
	if info.Size() > maxImageBytes {
		return "", nil, fmt.Errorf("read: image %q is %d bytes, above the %d-byte inline limit; downscale it or inspect it with terminal",
			path, info.Size(), maxImageBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("read: %w", err)
	}
	meta := map[string]any{
		"path":      path,
		"mime_type": mime,
		"bytes":     len(data),
		"attached":  true,
	}
	text := utils.FormatResult(
		fmt.Sprintf("read %s (image %s, %d bytes, attached)", path, mime, len(data)), meta)
	parts := []model.ContentPart{
		model.NewImageDataPart(base64.StdEncoding.EncodeToString(data), mime, ""),
	}
	return text, parts, nil
}
