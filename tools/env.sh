#!/usr/bin/env bash
# Portable environment for Cobble contest tools. All runtimes live under this
# directory so a packed Cobble tree can be unpacked and used without network.
TOOLS_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export COBBLE_TOOLS="$TOOLS_ROOT"
export COBBLE_HOME="$(cd "$TOOLS_ROOT/.." && pwd)"
export COBBLE_ROOTFS="$TOOLS_ROOT/rootfs"
export COBBLE_VENDOR_LIB="$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu:$COBBLE_ROOTFS/usr/lib:$COBBLE_ROOTFS/lib/x86_64-linux-gnu:$COBBLE_ROOTFS/lib:$TOOLS_ROOT/opt/radare2-root/usr/lib/x86_64-linux-gnu:$TOOLS_ROOT/opt/radare2-root/usr/lib"
export LD_LIBRARY_PATH="$COBBLE_VENDOR_LIB${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export PYTHONPATH="$COBBLE_HOME${PYTHONPATH:+:$PYTHONPATH}"
export PERL5LIB="$COBBLE_ROOTFS/usr/share/perl5:$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu/perl5/5.34:$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu/perl-base${PERL5LIB:+:$PERL5LIB}"
export MAGIC="$COBBLE_ROOTFS/usr/share/misc/magic.mgc"
export JAVA_HOME="$TOOLS_ROOT/opt/jdk-25.0.5+8"
export GHIDRA_HOME="$TOOLS_ROOT/opt/ghidra_12.2_PUBLIC"
export GOROOT="$TOOLS_ROOT/go"
export GOPATH="$COBBLE_HOME/.gopath"
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$COBBLE_HOME/.cache/go-build"
export GOTOOLCHAIN=local
export GOPROXY=off
export GOSUMDB=off
if [ -d "$COBBLE_HOME/vendor" ]; then export GOFLAGS="-mod=vendor${GOFLAGS:+ $GOFLAGS}"; fi
export PATH="$TOOLS_ROOT/opt/static-cli/bin:$TOOLS_ROOT/python/bin:$GOROOT/bin:$COBBLE_HOME/bin:$TOOLS_ROOT/bin:$TOOLS_ROOT/opt/static-cli/applets:$PATH"
