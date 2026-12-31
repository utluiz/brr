A token is a placeholder in braces that brr fills in for each file: `{date}`, `{counter}`, `{audio.title}`. Tokens work in any field whose text goes into the name.

## Type a brace

Type `{` and brr lists the tokens at the cursor, with what each one gives. Keep typing to narrow the list; press Enter to take one. Nothing to memorise.

![The list of tokens that opens after typing a brace, narrowed to the song tags](images/tokens.png)

## The ones you will use most

| Token | Gives | Example |
|---|---|---|
| `{name}` | The original name, without its extension | `IMG_4012` |
| `{ext}` | The original extension | `JPG` |
| `{counter:3}` | A number that counts up, with 3 digits | `001`, `002` |
| `{date:YYYY-MM-DD}` | The date the file was last modified | `2026-06-14` |
| `{taken:YYYY-MM-DD}` | The date a photo or a video was taken | `2026-06-11` |
| `{parent}` | The name of the folder | `Lisbon` |
| `{audio.title}`, `{audio.artist}`, `{audio.track:2}` | The tags of a song | `Last Platform`, `The Quiet Hours`, `01` |
| `{document.title}` | The title inside a PDF, an Office file or an e-book | `Annual Report` |

All of them, with photos, videos, fonts and scanned pages: [Token reference](Token-Reference).

## Put them together

In **Recipe**, add **New name → From a pattern**; in **Classic**, set **Name** to *Fixed*. Then write the name you want:

| Pattern | Result |
|---|---|
| `{audio.track:2} {audio.title}` | `01 Last Platform.mp3` |
| `{taken:YYYY-MM-DD}_{parent}_{counter:3}` | `2026-06-11_Lisbon_001.jpg` |
| `{document.title} ({document.created:YYYY})` | `Annual Report (2026).pdf` |

Tokens also work in smaller fields: a **Prefix** of `{date}_`, or a **Replace… With** of `{parent}`.

## After the colon, after the bar

| Write | To get |
|---|---|
| `{date:YYYYMMDD}` | A date in the format you choose. Type `:` and brr lists the formats |
| `{counter:3}`, `{audio.track:2}` | A number with that many digits |
| `{name:5}`, `{name:-3}` | The first 5 characters, the last 3 |
| `{name:2:}`, `{name::-3}`, `{name:2:5}` | All but the first 2, all but the last 3, the 3rd to the 5th |
| `{audio.title\|{name}}` | A fallback: the song's title, or the name when the song has none |
| `{{` and `}}` | The braces themselves |

## Good to know

- A token that brr does not know is flagged in its field. It is never written into a name as it stands.
- A file is opened only when a token asks for what is inside it.
- A missing value is empty: an MP3 without a title gives nothing for `{audio.title}`. That is what the fallback is for.
- Fields that hold a regular expression do not read tokens: `{2}` already means "twice" there.
