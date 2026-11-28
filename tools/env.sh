#!/usr/bin/env bash
# Portable environment for Cobble contest tools. All runtimes live under this
# directory so a packed Cobble tree can be unpacked and used without network.
#
# This file is sourced by every tools/bin/* wrapper and is also meant to be
# sourced from an interactive shell, so it must work under bash AND zsh.
#
# MIGRATION NOTES (2026-11-28) - do not undo these two constraints:
#
#  1. Never export LD_LIBRARY_PATH at all. Rootfs binaries run through
#     cobble_rootfs_exec(), which starts them with the rootfs loader and the
#     rootfs library set; everything else sees the host libraries untouched.
#     Two independent failures come from a global LD_LIBRARY_PATH:
#
#       a) "$COBBLE_ROOTFS/lib" and "$COBBLE_ROOTFS/lib/x86_64-linux-gnu" ship a
#          Debian 12 glibc 2.36 (libc.so.6, ld-linux, libm, libnss_*, ...).
#          Loading them on a modern host pairs the host loader (glibc 2.43 here)
#          with an old libc: SIGSEGV in the bundled CPython, "GLIBC_2.38 not
#          found" for git/head/realpath, "stack smashing detected" for
#          file/strings/r2.
#       b) "$COBBLE_ROOTFS/usr/lib*" ships OpenSSL 3.0 (libssl.so.3) and other
#          older vendor libraries. A HOST binary such as /usr/bin/curl (used by
#          tools/bin/curl, because the rootfs has no curl) then fails with
#          "libssl.so.3: version `OPENSSL_3.2.0' not found".
#
#     Rootfs binaries that need (b) - strings, objdump, zbarimg, capinfos,
#     tshark - work through the loader path instead.
#
#  2. Never export PERL5LIB pointing at the rootfs perl 5.34 site directories.
#     rootfs/usr/bin/exiftool uses "#!/usr/bin/perl", i.e. the HOST perl (5.40),
#     while PERL5LIB would force 5.34 modules into it, producing
#     "loadable library and perl binaries are mismatched". The rootfs value is
#     exported as COBBLE_ROOTFS_PERL5LIB and only applied where the rootfs perl
#     is actually executed (see tools/bin/exiftool).

# Portable self-location: works under bash and zsh, executed or sourced.
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
TOOLS_ROOT="$(cd "$(dirname "$_cobble_self")" && pwd)"
unset _cobble_self

export COBBLE_TOOLS="$TOOLS_ROOT"
export COBBLE_HOME="$(cd "$TOOLS_ROOT/.." && pwd)"
export COBBLE_ROOTFS="$TOOLS_ROOT/rootfs"

# Library set for ROOTFS binaries only (never exported to the caller).
_cobble_ld=""
for _dir in \
  "$COBBLE_ROOTFS/lib/x86_64-linux-gnu" \
  "$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu" \
  "$COBBLE_ROOTFS/usr/lib" \
  "$TOOLS_ROOT/opt/radare2-root/usr/lib/x86_64-linux-gnu" \
  "$TOOLS_ROOT/opt/radare2-root/usr/lib" \
  "$TOOLS_ROOT/opt/radare2-root/usr/lib64"; do
  [ -d "$_dir" ] || continue
  _cobble_ld="${_cobble_ld:+$_cobble_ld:}$_dir"
done
unset _dir
export COBBLE_ROOTFS_LDPATH="$_cobble_ld"
export COBBLE_VENDOR_LIB="$_cobble_ld"
unset _cobble_ld
export COBBLE_ROOTFS_LOADER="$COBBLE_ROOTFS/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2"

# radare2 in opt/ ships no RPATH and its libr_*.so live in its own usr/lib.
# Without this path the binaries silently load a HOST radare2 (6.0.5 here)
# instead of the bundled 6.2.4, so the wrappers must export it explicitly.
export COBBLE_RADARE2_HOME="$TOOLS_ROOT/opt/radare2-root"
export COBBLE_RADARE2_LIB="$COBBLE_RADARE2_HOME/usr/lib"

# Run a rootfs binary inside the Debian 12 loader and library set it was built
# for. Host binaries must never inherit these libraries (migration note 1).
cobble_rootfs_exec() {
  if [ -x "$COBBLE_ROOTFS_LOADER" ] && [ -n "$COBBLE_ROOTFS_LDPATH" ]; then
    exec "$COBBLE_ROOTFS_LOADER" --library-path "$COBBLE_ROOTFS_LDPATH" "$@"
  fi
  exec "$@"
}

# Run a rootfs binary with the rootfs DATA trees in place of the host ones.
# MIGRATION NOTE 4: the rootfs Wireshark 3.6.2 must not read a newer host
# /usr/share/wireshark (4.6.5 here); the mismatched Diameter dictionaries abort
# dissector registration with "Dissector bug: ./epan/proto.c:8906
# DISSECTOR_ASSERT_NOT_REACHED". A private mount namespace remaps those data
# directories for this process only and never modifies the host.
cobble_rootfs_exec_isolated() {
  if unshare -rm true 2>/dev/null; then
    COBBLE_NS_ROOTFS="$COBBLE_ROOTFS" \
    COBBLE_NS_LOADER="$COBBLE_ROOTFS_LOADER" \
    COBBLE_NS_LDPATH="$COBBLE_ROOTFS_LDPATH" \
    exec unshare -rm --propagation private /bin/sh -c '
      for _d in usr/share/wireshark usr/lib/x86_64-linux-gnu/wireshark; do
        [ -d "$COBBLE_NS_ROOTFS/$_d" ] || continue
        mkdir -p "/$_d" 2>/dev/null || true
        mount --bind "$COBBLE_NS_ROOTFS/$_d" "/$_d" 2>/dev/null || true
      done
      # Export instead of --library-path so extcap helpers spawned by tshark
      # (androiddump, sshdump, ...) inherit the rootfs libraries too.
      export LD_LIBRARY_PATH="$COBBLE_NS_LDPATH"
      exec "$COBBLE_NS_LOADER" "$@"
    ' cobble-rootfs "$@"
  fi
  cobble_rootfs_exec "$@"
}

export COBBLE_ROOTFS_PERL5LIB="$COBBLE_ROOTFS/usr/share/perl5:$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu/perl5/5.34:$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu/perl-base"
export PYTHONPATH="$COBBLE_HOME${PYTHONPATH:+:$PYTHONPATH}"
# MIGRATION NOTE 3: do not export MAGIC globally. The bundled CPython resolves
# python-magic to the HOST libmagic (5.46 here; no vendored libmagic is shipped),
# so pointing MAGIC at the rootfs magic.mgc (5.41) only produces "offset ...
# invalid" warnings and wrong results. Only tools/bin/file, which executes the
# rootfs file(1) 5.41, applies the matching database.
export COBBLE_ROOTFS_MAGIC="$COBBLE_ROOTFS/usr/share/misc/magic.mgc"
export JAVA_HOME="$TOOLS_ROOT/opt/jdk-25.0.5+8"
export GHIDRA_HOME="$TOOLS_ROOT/opt/ghidra_12.2_PUBLIC"
export GOROOT="$TOOLS_ROOT/go"
export GOPATH="$COBBLE_HOME/var/cache/gopath"
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$COBBLE_HOME/var/cache/go-build"
export GOTOOLCHAIN=local
export GOPROXY=off
export GOSUMDB=off
if [ -d "$COBBLE_HOME/vendor" ]; then export GOFLAGS="-mod=vendor${GOFLAGS:+ $GOFLAGS}"; fi
export PATH="$TOOLS_ROOT/opt/static-cli/bin:$TOOLS_ROOT/python/bin:$GOROOT/bin:$COBBLE_HOME/bin:$TOOLS_ROOT/bin:$TOOLS_ROOT/opt/static-cli/applets:$PATH"
