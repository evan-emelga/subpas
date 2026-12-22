#!/usr/bin/env bash
# Builds small ffmpeg and ffprobe programs with only the parts that SubPas uses.
#
#   scripts/build-ffmpeg.sh windows   on Linux, needs gcc-mingw-w64-x86-64 and nasm
#   scripts/build-ffmpeg.sh macos     on macOS, makes universal programs, needs nasm
#   scripts/build-ffmpeg.sh native    for tests on this computer
#
# The programs go to build/ffmpeg/<target>/.
set -euo pipefail

version=9.1
sha256=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433

target=${1:?usage: build-ffmpeg.sh windows|macos|native}
root=$(cd "$(dirname "$0")/.." && pwd)
out=$root/build/ffmpeg/$target
work=${FFMPEG_WORK:-$root/build/ffmpeg/work}
jobs=$(getconf _NPROCESSORS_ONLN)
mkdir -p "$out" "$work"

archive=$work/ffmpeg-$version.tar.xz
[ -f "$archive" ] || curl -fsSL -o "$archive" "https://ffmpeg.org/releases/ffmpeg-$version.tar.xz"
echo "$sha256  $archive" | shasum -a 256 -c - >/dev/null
source=$work/ffmpeg-$version
[ -d "$source" ] || tar -xJf "$archive" -C "$work"

# There are no GPL parts here, so the LGPL 2.1 license applies.
common=(
  --disable-everything --disable-autodetect --disable-network --disable-doc
  --disable-debug --disable-ffplay --disable-avdevice --disable-swscale
  --enable-protocol=file,pipe
  --enable-demuxer=matroska,mov,avi,mpegts,srt,ass
  --enable-muxer=matroska,pcm_s16le,srt,null
  --enable-parsers --enable-bsfs
  --enable-decoder=aac,aac_latm,ac3,eac3,dca,truehd,mlp,flac,alac,opus,vorbis,mp2,mp2float,mp3,mp3float,wmav2,wmapro
  --enable-decoder=pcm_s16le,pcm_s16be,pcm_s24le,pcm_s24be,pcm_s32le,pcm_f32le,pcm_bluray,pcm_dvd
  --enable-decoder=hevc,h264,vp9,vc1,mpeg2video,mpeg4
  --enable-decoder=movtext,subrip,srt,ass,ssa
  --enable-encoder=pcm_s16le,subrip,srt,ass,ssa
  --enable-filter=aresample,aformat,anull,asetnsamples,pan
)

build() { # name, then extra configure options
  local dir=$work/$name
  rm -rf "$dir" && mkdir -p "$dir" && cd "$dir"
  "$source/configure" "${common[@]}" "$@" >configure.log 2>&1 || { tail -40 configure.log ffbuild/config.log; exit 1; }
  make -j"$jobs" ffmpeg"$ext" ffprobe"$ext" >make.log 2>&1 || { grep -m5 -B2 -A8 'error' make.log || tail -40 make.log; exit 1; }
}

ext=
case $target in
  windows)
    ext=.exe name=windows
    build --arch=x86_64 --target-os=mingw32 --cross-prefix=x86_64-w64-mingw32- \
      --enable-w32threads --disable-pthreads --extra-ldflags=-static
    x86_64-w64-mingw32-strip -o "$out/ffmpeg.exe" ffmpeg.exe
    x86_64-w64-mingw32-strip -o "$out/ffprobe.exe" ffprobe.exe
    ;;
  macos)
    for arch in arm64 x86_64; do
      name=macos-$arch
      build --arch=$arch --enable-cross-compile --target-os=darwin --cc="clang -arch $arch" \
        --extra-cflags=-mmacosx-version-min=11.0 --extra-ldflags=-mmacosx-version-min=11.0
    done
    for program in ffmpeg ffprobe; do
      lipo -create -output "$out/$program" "$work/macos-arm64/$program" "$work/macos-x86_64/$program"
      strip "$out/$program" 2>/dev/null
      codesign --force --sign - "$out/$program"
    done
    ;;
  native)
    name=native
    build
    cp ffmpeg ffprobe "$out/"
    ;;
  *) echo "unknown target: $target" >&2; exit 1 ;;
esac
cp "$source/COPYING.LGPLv2.1" "$out/FFmpeg-LGPL-2.1.txt"
ls -l "$out"
