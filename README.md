# Download2 —— Downloads 自动转移小工具

监控当前用户的 Downloads 目录，**新文件下载成功之后**自动搬到指定目录。

也支持屏幕二维码识别：点药丸上的「扫一扫」抓一帧屏幕，解出的一个链接直接交给浏览器，其余（多个或非链接）写进剪贴板。

识别走原生库 zxing-cpp（Apache-2.0，静态链进 exe，不随带任何 DLL）——这是**默认构建**，出货的那份就是它：

```
git submodule update --init --depth 1 external/zxing-cpp
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

默认这条路要 MinGW-w64 + CMake + Ninja。装不了这套工具的机器用 `-NoZxing` 跳过原生库；那份构建里扫一扫会直接说「这个版本没带二维码识别库」，不会假装屏幕上没有码：纯 Go 的兜底引擎已经删了，照片级糊码它一颗都捞不到。

