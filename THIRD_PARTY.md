# Third-party software

## FFmpeg 9.1

SubPas starts the separate programs `ffmpeg` and `ffprobe` from the FFmpeg project (https://ffmpeg.org). They use the GNU Lesser General Public License 2.1 or later, without GPL parts. The license text is in `FFmpeg-LGPL-2.1.txt`.

- Source code: https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz
- Build steps: `scripts/build-ffmpeg.sh` in https://github.com/evan-emelga/subpas

You can replace both programs with your own build.

## Silero VAD v6

The speech detection uses the network weights from https://github.com/snakers4/silero-vad.

    MIT License
    
    Copyright (c) 2020-present Silero Team
    
    Permission is hereby granted, free of charge, to any person obtaining a copy
    of this software and associated documentation files (the "Software"), to deal
    in the Software without restriction, including without limitation the rights
    to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
    copies of the Software, and to permit persons to whom the Software is
    furnished to do so, subject to the following conditions:
    
    The above copyright notice and this permission notice shall be included in all
    copies or substantial portions of the Software.
    
    THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
    IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
    FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
    AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
    LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
    OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
    SOFTWARE.

## Go modules

- Wails (https://wails.io), MIT license
- golang.org/x/sys and golang.org/x/text, BSD 3-Clause license
- The other modules in `go.mod` come with Wails.

## Test data

The clips and times in the `testdata` folders come from *His Girl Friday* (1940) and *Charade* (1963). Both films are in the public domain in the United States. The cue times come from volunteer subtitles on Wikimedia Commons. The text of those subtitles is not in this repository.
