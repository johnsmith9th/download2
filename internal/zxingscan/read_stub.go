//go:build !zxingcpp || !cgo

package zxingscan

import "image"

// Available 是假的：标签没开（或没启用 cgo）时，这个包不参与解码，调用方照旧走 gozxing。
func Available() bool { return false }

// Read 空实现。
func Read(*image.Gray, Options) ([]Hit, error) { return nil, nil }
