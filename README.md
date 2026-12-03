# Download2 —— Downloads 自动转移小工具

监控当前用户的 Downloads 目录，**新文件下载成功之后**自动搬到指定目录。

也支持屏幕二维码识别：点药丸上的「扫一扫」抓一帧屏幕，解出的一个链接直接交给浏览器，其余（多个或非链接）写进剪贴板。

识别优先走原生库 zxing-cpp（Apache-2.0，静态链进 exe，不随带任何 DLL）——出货的那份就是这么编的：

```
git submodule update --init --depth 1 external/zxing-cpp
powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Zxing
```

这条路要 MinGW-w64 + CMake + Ninja。编不动就用不带 `-Zxing` 的构建，扫一扫退回纯 Go 的 gozxing，也就是以前所有版本的行为。

