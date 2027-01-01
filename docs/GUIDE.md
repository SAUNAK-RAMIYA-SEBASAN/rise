# The rise guide

What each part of rise does, how to use it, and why some things are the way they are.

[Views](#views) · [Editing](#editing) · [Preview](#preview) · [Pictures and media](#pictures-and-media) · [Files and tabs](#files-and-tabs) · [Protecting your text](#protecting-your-text) · [Shortcuts](#shortcuts) · [Settings](#settings) · [Security](#security)

## Views

- **First view:** a Markdown file opens in Preview, ready to be read. New and empty files, and other text files such as `LICENSE`, open in Edit.
- **One view at a time.** Edit and Preview each use the whole window. `Ctrl+E` or a click on `[ Edit | Preview ]` switches, and you stay at the same place in the text. If you have scrolled in Preview, the cursor in Edit moves along, so you can type right where you were reading.
- **Reading view:** `R` in Preview hides the bars.
- **Your terminal's look:** rise uses the font, the background and the 16 colors of your terminal. Set `NO_COLOR` to do without colors.
- **Line numbers** always count the lines of the file, in Preview too.
- **Word wrap** follows the window size and never changes the file.

## Editing

- **Lists** continue when you press `Enter`.
- **Undo and redo** are kept separately for each tab.
- **Find and replace** with `Ctrl+F` and `Ctrl+R`.
- **Tables:** `Ctrl+T` lines up the columns of the table at the cursor. rise never does this by itself.
- **Mouse:** click to move, drag to select, scroll with the wheel.

## Preview

- **Headings** show their level by the line below them: double for `#`, single for `##`, dotted for `###`. `####` is bold only, and the two smallest are also italic.
- **Text:** lists, quotes, tables, task lists, strikethrough, footnotes, definition lists, frontmatter, marked text, curly quotes, and sub- and superscript (`H~2~O`, `x^2^`).
- **Code in a sentence** is green and italic, without its backticks.
- **Code blocks** have colors for most languages. `[copy]` copies the block without its last line break, so a shell does not run it at once.
- **Diagrams:** a `mermaid` code block with a flowchart or a sequence diagram is drawn.
  - Where two lines cross, one passes below the other. They are joined only at a corner or a branch such as `┴`. In a sequence diagram, the frame of a `loop` or `alt` runs through the lines of the people in it.
  - Colors, links and clicks in a diagram do nothing.
  - If anything in it cannot be drawn right, you see the source, and below it the reason. "Wider than the window" can go away in a larger window or with a smaller font.
- **Math:** `$...$` in a line, and `$$` around a formula of its own, drawn over several lines.
- **Check boxes:** a click changes one letter in the source. `Ctrl+Z` in Edit undoes it.
- **Links:** web and mail links open in your browser and mail program. The address stands behind the text.
- **Badges and web pictures:** only their text is shown, with the address behind it. A long address is cut to its site, as in `https://github.com/…`. Links to Markdown and text files open in a new tab.
- **Without a mouse:** `Tab` selects the next link, check box or `[copy]`, and `Enter` uses it.

## Pictures and media

- **Pictures:** PNG, JPG, WebP, SVG and GIF (first frame), written on a line of their own as `![text](picture.png)`. The path starts at the folder of the Markdown file.
- **In tables,** pictures are drawn in their cells when the columns are wide enough. Otherwise the cell shows a number, and the picture comes below the table with the same number.
- **Video and audio:** `![My talk](talk.mp4)` becomes a line with name, kind and size. A click or `Enter` opens it in your default player. rise knows `.mp4`, `.m4v`, `.webm`, `.mkv`, `.mov`, `.ogv`, `.mp3`, `.wav`, `.ogg`, `.oga`, `.opus`, `.flac`, `.m4a` and `.aac`.

## Files and tabs

- **Start:** `rise` alone lists the Markdown files in the folder and the folders in it, newest first. With file names, it opens those.
- **File list:** `Enter` opens a file in Preview, or in Edit if it is empty. `Esc` goes back to the list, from Edit only while nothing has been typed. `/` searches by name, `N` starts a new file, and `T` opens the tabs of the last time, with their places. Hidden folders, `node_modules` and links are left out. The search stops after 5,000 files, 12 folders deep, or 5 seconds, and says so.
- **Print:** `rise --print notes.md` prints the preview and ends. It has colors in a terminal. In a file or another program it is plain text.
- **Pipe:** `some-program | rise` shows the text in Preview. It is not kept unless you save it.
- **Dropping a file** on the window opens it if you are in Preview or in the file list. In Edit, the path goes into the text; press `Ctrl+O` right after to open the file instead.
- **Windows Explorer:** `rise --register` adds rise to "Open with", only for your user. It does not become the default program.
- **Unchanged details:** the encoding mark (BOM) and the line endings of a file stay as they were.

## Protecting your text

- **Saving** writes a new file next to the old one and then swaps them. If that fails, the old file is still whole.
- **After a crash,** the next start offers the unsaved text. Copies are written about 2 seconds after you stop typing, and every 30 seconds in files over 1 MB. They are plain text on your computer, and are deleted when you save or discard the text.
- **Changes by other programs** are noticed every 3 seconds. Without unsaved text, the tab takes the new contents. Otherwise `Ctrl+S` asks what to do.
- **Differences:** press `V` in that question, or in the one after a crash, to see what differs. Lines with `-` are on disk, lines with `+` are yours. `N` and `P` go to the next and the previous difference, and `Esc` goes back to the question. Nothing is changed or merged here.
- **Auto-save** is off. When on, it saves 1.5 seconds after the last change.

## Shortcuts

| Key | What it does |
| --- | --- |
| `Ctrl+E` | Switch between Edit and Preview |
| `Ctrl+S` | Save |
| `Ctrl+O` | Open a file or a recent file |
| `Ctrl+N`, `Ctrl+W` | New tab, close tab |
| `Ctrl+PgDn`, `Ctrl+PgUp`, `Alt+1` to `Alt+9` | Next, previous, or a certain tab |
| `Ctrl+F`, `Ctrl+R` | Find, find and replace |
| `Ctrl+L` | Go to a heading |
| `Ctrl+P` | All commands |
| `Ctrl+G`, or `?` in Preview | All shortcuts |
| `Ctrl+Q` | Quit |
| **In Edit** | |
| `Ctrl+Z`, `Ctrl+Y` | Undo, redo |
| `Ctrl+C`, `Ctrl+X`, `Ctrl+V`, `Ctrl+A` | Copy, cut, paste, select all |
| `Ctrl+T` | Line up the table at the cursor |
| `Shift` with a movement key | Select |
| `Ctrl+←`, `Ctrl+→` | Move by word |
| `Home`, `End`, `Ctrl+Home`, `Ctrl+End` | Start and end of the row, start and end of the file |
| **In Preview** | |
| `Tab`, `Shift+Tab` | Next or previous link, check box or `[copy]` |
| `Enter` | Open, tick or copy the selected one |
| `R` | Reading view |
| `Esc` | Back to the file list, if rise began with it |
| **In the file list** | |
| `Enter` | Open |
| `/` | Find a file |
| `T` | Open the tabs of the last time |
| `N` | New file |
| `Esc` | Back to the open tabs |

## Settings

Press `Ctrl+P` and choose **Open the settings file**. It is `config.json` in `%APPDATA%\rise`, or in the matching folder on macOS and Linux.

| Setting | At first | What it does |
| --- | --- | --- |
| `line_numbers` | `true` | Show line numbers |
| `colors` | `true` | Color Markdown in Edit and code in Preview |
| `text_width` | `100` | Widest text column in Preview, from 20 to 1000 |
| `images` | `true` | Show pictures, not only their text |
| `auto_save` | `false` | Save by itself |
| `restore_tabs` | `true` | Remember the open tabs, so that `T` in the file list can open them again |

## Security

rise treats every file as if it came from a stranger. These are the rules it follows.

| Risk | What rise does |
| --- | --- |
| A file tries to run something | rise has no feature that runs commands. HTML and scripts are only shown as text. |
| A link starts a program | Only `http`, `https` and `mailto` links go to other programs, only when you click or press a key, and never through a shell. A mail link cannot attach files. |
| A "video" is really a program | Only a fixed list of video and audio types opens. Playlists, symbolic links and Windows Media files are refused, since they can lead elsewhere. |
| A picture tells somebody that you opened the file | rise itself loads nothing from the internet. Pictures and links with Windows network paths (`\\server\...`) are refused too, since they can give away your Windows login. |
| Hidden codes in the text take control of the terminal | Control characters and invisible characters that can disguise text are removed or made visible before anything is drawn. The file itself is not changed. |
| A picture is made to fill the memory | Size and dimensions are checked before a picture is opened. SVG has its own small renderer with a limit on its work. |
| A huge or twisted file freezes rise | Files are limited to 10 MB and Preview has limits for each kind of content. The worst test files still took several hundred MB of memory, or up to 10 seconds to open. |
| A link in the folder leads to another place | The list at the start leaves links out. The one of `Ctrl+O` shows where such a link leads before you open it. |

What rise cannot protect you from:

- A web page, or a bug in your browser or media player, after you open something in it.
- Other programs of the same user reading your files or the recovery copies.

Found a security problem? Please report it privately under **Security** on the GitHub page if that is offered there, not in a public issue.
