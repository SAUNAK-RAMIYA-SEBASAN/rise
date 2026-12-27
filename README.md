# rise

A Markdown editor and preview for the terminal. It uses your terminal's own font and colors, shows one view at a time over the whole window, and switches between them with `Ctrl+E` or a click on `[ Edit | Preview ]`.

It is made for Windows. The macOS and Linux versions are built from the same code and get the same automated tests. By hand, Linux was only tried briefly (in WSL), and **macOS not at all yet**.

## Install

Download the file for your system from the [releases page](https://github.com/SAUNAK-RAMIYA-SEBASAN/rise/releases), unpack it, and put `rise` in a folder that is in your `PATH`.

The programs are not signed. Windows may show "Windows protected your PC": choose **More info**, then **Run anyway**. On macOS, run `xattr -d com.apple.quarantine rise` once.

To build it yourself, install [Go](https://go.dev/dl/) and run this in a copy of the repository:

```
go build -o rise.exe .
```

Leave out `.exe` on macOS and Linux.

## Use

```
rise                     open the tabs of the last time again
rise notes.md todo.md    open files in tabs
some-program | rise      show the output of a program in Preview
rise --print notes.md    print the preview as plain text
rise --register          add rise to "Open with" in Windows Explorer
rise --unregister        undo that
```

Press `Ctrl+G` in any view for all shortcuts, or `Ctrl+P` for all commands. The most important ones:

| Key | What it does |
| --- | --- |
| `Ctrl+E` | Switch between Edit and Preview |
| `Ctrl+S`, `Ctrl+O`, `Ctrl+N`, `Ctrl+W` | Save, open, new tab, close tab |
| `Ctrl+F`, `Ctrl+R` | Find, replace |
| `Ctrl+L` | Go to a heading |
| `Ctrl+T` | Line up the columns of a table |
| `Tab`, then `Enter` | In Preview: open a link, tick a check box, copy a code block |
| `Ctrl+Q` | Quit |

## What it does

- **Edit:** colors for Markdown, lists that continue by themselves, tabs with their own undo, find and replace, and files up to 10 MB.
- **Preview:** tables, task lists, footnotes, definition lists, code with colors, and LaTeX math, drawn over several lines where needed.
- **Pictures:** PNG, JPG, WebP, GIF (first frame) and SVG from your own disk. They are sharp in terminals that can show images, such as WezTerm and recent versions of Windows Terminal, and coarse blocks elsewhere.
- **Video and audio:** a line with the name and size. A click opens the file in your own player.
- **Your text is safe:** saving never leaves half a file, a crash loses a few seconds at most, and a file that another program has changed is not overwritten without asking.
- **Offline:** nothing is ever loaded from the internet. HTML is shown as text.

## Good to know

- Dropping a file on the window opens it in Preview. In Edit, the path goes into the text; press `Ctrl+O` right after to open the file instead. This only works in terminals that paste the path of a dropped file.
- In Windows PowerShell 5, text piped to another program loses letters outside plain English. Run `$OutputEncoding = [Text.UTF8Encoding]::new($false)` first, or use PowerShell 7.
- The settings are in `config.json`. **Open the settings file** in the command list (`Ctrl+P`) opens it.
- Mermaid diagrams are shown as their source.

## License

[MIT](LICENSE). The downloads also contain the licenses of the libraries rise uses.
