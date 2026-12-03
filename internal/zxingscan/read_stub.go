//go:build !zxingcpp || !cgo

package zxingscan

import "image"

// Available 是假的：标签没开（或没启用 cgo）时，这个包既不读也不写。
func Available() bool { return false }

// Read 没有兜底实现——原生库没链进来就解不了照片级的码，明确报错比静默返回 0 个好。
func Read(*image.Gray, Options) ([]Hit, error) { return nil, ErrNoNative }
