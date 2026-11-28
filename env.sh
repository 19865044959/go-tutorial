# 使用本教程配套的本地 Go 工具链（不要覆盖系统 go）
# 用法：source /mnt/d/work/Compiler/go-tutorial/env.sh
export GOROOT=/mnt/d/work/Compiler/go
export PATH="$GOROOT/bin:$PATH"
export GOTOOLCHAIN=local   # 禁止自动下载/切换工具链，保证实验和源码是同一套

echo "GOROOT=$GOROOT"
go version
