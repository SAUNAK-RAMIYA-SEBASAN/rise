![rise: a blackpilled markdown editor and preview for your terminal](assets/banner.svg)

[![ci](https://github.com/SAUNAK-RAMIYA-SEBASAN/rise/actions/workflows/ci.yml/badge.svg)](https://github.com/SAUNAK-RAMIYA-SEBASAN/rise/actions/workflows/ci.yml)
[![Go 1.27](https://img.shields.io/badge/Go-1.27-000?logo=go)](https://go.dev)
[![Windows, macOS, Linux](https://img.shields.io/badge/runs_on-Windows_%7C_macOS_%7C_Linux-000)](#install)
[![Works offline](https://img.shields.io/badge/works-offline-000)](docs/GUIDE.md#security)
[![MIT license](https://img.shields.io/badge/license-MIT-000)](LICENSE)

[![Bubble Tea v2](https://img.shields.io/badge/Bubble_Tea-v2-6b50ff)](https://github.com/charmbracelet/bubbletea)
[![Bubbles v2](https://img.shields.io/badge/Bubbles-v2-6b50ff)](https://github.com/charmbracelet/bubbles)
[![Lip Gloss v2](https://img.shields.io/badge/Lip_Gloss-v2-6b50ff)](https://github.com/charmbracelet/lipgloss)
[![goldmark](https://img.shields.io/badge/goldmark-Markdown-6b50ff)](https://github.com/yuin/goldmark)
[![chroma v2](https://img.shields.io/badge/chroma-v2-6b50ff)](https://github.com/alecthomas/chroma)

**rise** is a blackpilled Markdown editor and preview that lives in your terminal. Write in one view, press `Ctrl+E`, and read the finished page in the other. It is a single program that takes on your terminal's font and colors and never loads anything from the internet.

| Edit | Preview |
| --- | --- |
| ![Markdown source with colors and line numbers](assets/edit.png) | ![The same file as a finished page, with a table, code and a formula](assets/preview.png) |
| **Mermaid as you write it** | **Mermaid as rise draws it** |
| ![The source of a flowchart and a sequence diagram](assets/mermaid-edit.png) | ![The same two diagrams, drawn with boxes and arrows](assets/mermaid-preview.png) |
| **Pictures and media** | **Every command, searchable** |
| ![A picture, a video line and an audio line in Preview](assets/media.png) | ![The command list](assets/commands.png) |
| **Your files, newest first** | **What another program changed** |
| ![The list of Markdown files in a folder](assets/files.png) | ![The differences between the file on disk and the open text](assets/diff.png) |

[Features](#features) · [Install](#install) · [Use](#use) · [Tech stack](#tech-stack) · [Known limits](#known-limits) · [Full guide](docs/GUIDE.md)

## Features

- **File list:** `rise` alone lists the Markdown files in the folder and the folders in it. Pick one to read it.
- **Edit:** Markdown colors, lists that continue by themselves, tabs with their own undo, find and replace, table alignment, and files up to 10 MB.
- **Preview:** tables, task lists you can tick, footnotes, colored code with a copy button, and LaTeX math.
- **Diagrams:** Mermaid flowcharts and sequence diagrams, drawn with box characters.
- **Pictures:** PNG, JPG, WebP, SVG and GIF (first frame) from your own disk, right in the terminal.
- **Video and audio:** shown as a line with name and size. A click opens the file in your own player.
- **Your text is safe:** a failed save leaves the old file as it was, a crash normally costs a few seconds of typing, and changes made by another program are not overwritten without asking. rise can show what differs.
- **Private:** web pictures are never loaded, and HTML is only shown as text.

[The guide](docs/GUIDE.md) explains every feature, all shortcuts, the settings and [the security decisions](docs/GUIDE.md#security).

## Install

1. Download the file for your system from the [releases page](https://github.com/SAUNAK-RAMIYA-SEBASAN/rise/releases).
2. Unpack it into a folder that will stay, such as `D:\Tools\rise`.
3. [Make it run from anywhere](#run-it-from-anywhere), then try `rise notes.md`.

The programs are not signed, so your system may warn you once:

- **Windows:** choose **More info**, then **Run anyway**.
- **macOS:** run `xattr -d com.apple.quarantine rise`.

### With Go

Install [Go](https://go.dev/dl/) 1.27 or newer, then run this in a terminal:

```
go install github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2@latest
```

This builds `rise` on your computer and puts it into Go's program folder: `C:\Users\<you>\go\bin` on Windows, `~/go/bin` on macOS and Linux. Run the same command again to update.

To build from a copy of the source instead:

```
git clone https://github.com/SAUNAK-RAMIYA-SEBASAN/rise.git
cd rise
go install .
```

### Run it from anywhere

Your terminal finds `rise` in every folder and on every drive once the folder that holds it is in your `PATH`. Go's program folder often is already: open a new terminal and run `rise --version`. If that prints a version, you are done.

**Windows**

1. In the Start menu, search for **Edit environment variables for your account** and open it.
2. Select **Path**, then **Edit**, then **New**.
3. Enter the folder that holds `rise.exe`, such as `D:\Tools\rise`, and press **OK** in both windows.
4. Open a new terminal and run `rise --version`.

**macOS and Linux**

Add this line to `~/.zshrc` (macOS) or `~/.bashrc` (most Linux systems), with the folder that holds `rise`, then open a new terminal:

```
export PATH="$PATH:$HOME/go/bin"
```

### Undo it

1. If you used `rise --register`, run `rise --unregister` first.
2. Delete `rise.exe` (`rise` on macOS and Linux).
3. If you added a folder to your `PATH`, remove that entry or line again. Leave Go's program folder in if you use other Go programs.
4. To remove the settings too, delete `%APPDATA%\rise` and `%LOCALAPPDATA%\rise` on Windows, `~/Library/Application Support/rise` on macOS, or `~/.config/rise` on Linux. This also deletes text that was recovered after a crash and not saved yet.

rise is made for Windows. The macOS and Linux versions come from the same code and get the same automated tests. By hand, Linux was only tried briefly (in WSL), and **macOS not at all yet**.

## Use

```
rise                     list the Markdown files in this folder
rise notes.md todo.md    open files in tabs, to read them or write (Ctrl+E)
some-program | rise      show the output of a program in Preview
rise --print notes.md    print the preview, in color if it goes to a terminal
rise --register          add rise to "Open with" in Windows Explorer
rise --unregister        undo that
rise --help              show all options
```

| Key | What it does |
| --- | --- |
| `Ctrl+E` | Switch between Edit and Preview |
| `Ctrl+S`, `Ctrl+O`, `Ctrl+N`, `Ctrl+W` | Save, open, new tab, close tab |
| `Ctrl+F`, `Ctrl+R` | Find, replace |
| `Ctrl+L` | Go to a heading |
| `Tab`, then `Enter` | In Preview: open a link, tick a check box, copy a code block |
| `Ctrl+P` | All commands |
| `Ctrl+G` | All shortcuts |
| `Ctrl+Q` | Quit |

## Tech stack

| Part | Built with |
| --- | --- |
| Language | [Go](https://go.dev) |
| Terminal interface | [Bubble Tea v2](https://github.com/charmbracelet/bubbletea), [Bubbles v2](https://github.com/charmbracelet/bubbles), [Lip Gloss v2](https://github.com/charmbracelet/lipgloss) |
| Reading Markdown | [goldmark](https://github.com/yuin/goldmark) |
| Code colors | [chroma](https://github.com/alecthomas/chroma) |
| WebP, and fonts for SVG text | [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) |
| Editor, page layout, math and SVG drawing | written for rise |
| Tests and releases | GitHub Actions on Windows, macOS and Linux |

## Known limits

- Files can be at most 10 MB.
- Pictures are sharp only in terminals that can show images, such as WezTerm and recent versions of Windows Terminal. Others get coarse colored blocks.
- GIFs do not move, and video and audio do not play inside rise.
- Mermaid: groups (`subgraph`), rare shapes and types other than flowcharts and sequence diagrams are shown as their source, with the reason.

<details>
<summary><b>More limits</b></summary>

- **Pictures** must be on a line of their own or in a table cell. Inside a sentence, their text is shown instead. The same goes for HTML `<img>` tags and full paths such as `C:\pictures\a.png`.
- **SVG:** patterns, arrow heads made with markers, embedded pictures and text along a curve are not supported. Such a file shows its text and the reason. Shadows and other filters are left out.
- **Math** covers the common part of LaTeX. Anything else is shown as its source, never as a wrong formula.
- **Dropped files** work only in terminals that paste the path of the file.
- **Windows PowerShell 5** loses letters outside plain English when it pipes text to another program. Run `$OutputEncoding = [Text.UTF8Encoding]::new($false)` first, or use PowerShell 7.
- **Very large files:** 10 MB of ordinary text takes 1 to 1.5 seconds to appear in Preview, and unusual ones take several seconds.
- **Two versions of a file:** rise shows the differences and asks which one to keep, but cannot merge them.
- **The file list** stops after 5,000 files, 12 folders deep, or 5 seconds, and says so. It leaves out hidden folders, `node_modules` and links.

</details>

## License

[MIT](LICENSE). The downloads also contain the licenses of the libraries rise uses.
