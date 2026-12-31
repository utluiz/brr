Many files carry facts about themselves: a song its title and artist, a photo its camera and date, a document its author. brr reads them into names, and for songs it can write them too.

## See what a file holds

Right-click one file and choose **Show File Tags**.

![The tags of a song: title, artist, album, track, year, duration and bit rate, each with its token](images/tags-dialog.png)

Each line ends with the [token](Tokens) that puts that value in a name. So `{audio.track:2} {audio.title}` turns `track1.mp3` into `01 Last Platform.mp3`.

| Kind of file | brr reads |
|---|---|
| Songs (MP3, M4A, FLAC, Ogg, Opus, WAV, AIFF, WMA) | Title, artist, album, track, year, genre and more; duration and bit rate |
| Photos (JPEG, HEIC, PNG, TIFF, WebP, AVIF and raw files) | Date taken, camera, lens, exposure, place, title, keywords, rating; size in pixels |
| Videos (MP4, QuickTime, Matroska, WebM) | Date recorded, duration, size, frame rate, codec, camera |
| Documents (PDF, Word, Excel, PowerPoint, OpenDocument, EPUB) | Title, author, date, pages; series and ISBN of a book |
| Fonts (TrueType, OpenType, WOFF) | Family, style, name, version |

The exact tokens: [Token reference](Token-Reference).

## Write a tag

In [Recipe mode](Recipe-Mode), add a **Tags** step: **Write** a text **into the tag** you choose. The text reads tokens, so a tag can be filled from the name, the folder, a counter or another tag.

![Two steps on an album: a new name from the tags, and the artist written into the Album artist tag](images/tags-step.png)

- **The preview shows each tag** under the new name: what it holds now and what it will hold.
- **The button reads Update** when the steps write into files, and **Undo Update** gives the files back what they held.
- **A song that another program changed since** is left as it is, and Undo says so.
- **Only where the name matches** takes the text out of the name: with `^(\d+) (.+)$`, write `$2` into Title and `$1` into Track.
- An empty text takes the tag away.

**Tags that can be written:** Title, Artist, Album, Album artist, Composer, Genre, Year, Track, Disc, Beats per minute. **In:** MP3 and FLAC files. A link to a song is renamed like any item, but its tags are neither read nor written: choose the song itself.

A Tags step leaves the name alone. Put it before or after the steps that rename: it sees the name as the steps before it left it.
