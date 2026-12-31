# Edge cases and known limits

How brr behaves where names, dates, files and input are unusual, and the test that holds each rule. The rules themselves are in [actions.md](actions.md) and [safety.md](safety.md).

- Open: [known limits](#known-limits) and [not built](#not-built).
- A `Test…` name is a Go test of the package named above its table. "Window check" is a step of `mise run test:window`, in [check_native.go](../../cmd/brr-gui/check_native.go).

## Engine and safety

Tests in [`core/`](../../core/).

| Case | Behaviour | Test |
|---|---|---|
| A typed `é` and a name stored as `e` + accent | Compared in one form. A name keeps the form it has; only `unicode_normalize` changes it | `TestAccentsAreComparedInOneForm`, `TestUnicodeNormalizeChangesTheFormOnDisk` |
| Two names that differ only in accent form, which NTFS and ext4 can hold | One name for every conflict check | `TestAccentFormsAreOneName` |
| A rule that leaves a name empty, such as `.txt` alone | Error on that file | `TestAnEmptiedNameIsAnError` |
| A crash during a run | Each step is noted in the journal before it runs and confirmed after; the journal reaches the disk about once a second. Undo puts back the confirmed steps and looks in the folder for the one under way | `TestJournalNotesAStepBeforeItRuns`, `TestUndoAfterACrashChecksTheNotedSteps` |
| A rollback that cannot finish | Undo puts back what is left | `TestUndoAfterAnUncleanRollback` |
| Two runs at once, or Undo during a run | The second is refused: a lock file in the state folder | `TestARunInAnotherProgramHoldsTheLock` |
| A file that another program replaced or edited after the preview | The run stops before it starts, names the file and renames nothing. Each item is compared with what the preview saw: its type, on macOS and Linux the number the disk knows it by, and for a file its size and date | `TestARunStopsAtAFileThatChangedSinceThePreview`, `TestTheCheckBeforeARunAsksTheFolderToo`, `TestRenameStopsAtAFileThatChangedSinceTheList` (`gui/`) |
| A file that another program replaces while the run is under way | Each item is looked at again right before its step, and compared with what the disk said of it the last time the run asked. One that is another by now, or cannot be asked about, is not touched: the run stops there and puts back the names it had changed | `TestARunLooksAtEachFileBeforeItsStep`, `TestTheLookAtAnItemBeforeItsStep`, `TestTheLooksOfARunAtAnItem`, `TestARunOnADiskThatNumbersFilesByName` |
| A file that is gone when the run begins, and another that takes its name before its step | What has the name is held to what the preview saw. Another file is not renamed for it, and the run is put back | `TestARunHoldsWhatTookTheNameOfAMissingFileToThePreview` |
| A renamed file that another program replaces before the run is put back | A run puts back only what it renamed. The other file keeps the name, the run says so, and Undo is offered. The same holds for a name whose file was gone right after its step, or was not of the kind and size it had before: the run cannot tell what has the name later | `TestARunPutsBackOnlyWhatItRenamed`, `TestARunLeavesAloneWhatItLostSightOf` |
| A macOS package (`.app`, `.photoslibrary`) in a scan of subfolders | One item, never entered | `TestScanTreatsAPackageAsOneItem` |
| A link to a folder | Renamed as the item it is; never followed | `TestLinksAreRenamedAndNeverFollowed` |
| A history folder with `[` or `*` in its name | Read as the folder it is, not as a pattern | `TestLastJournalUsesLiteralDirectory` |
| The hidden attribute of Windows | Read | `TestScanReadsTheWindowsHiddenAttribute` |
| A path typed in another case | Spelled as on disk | `TestScanSpellsATypedPathAsOnDisk` |
| A name that ends in a dot or a space | Warning; error on Windows | `TestNameRules` |
| A name of 255 UTF-16 units | Taken, as macOS and Windows count. Over 255 bytes: warning, and error on Linux | `TestNameRules` |
| `COM0`, `LPT0`, `CONIN$` | Reserved on Windows, like `CON` and `COM1` | `TestWindowsReservedNames` |
| A folder that holds `İ.txt` on a volume that ignores case | The case probe tries a plain name first | `TestCaseProbeWithTurkishNames` |
| FAT32 on macOS: a name with an accent, stored as Windows writes it | Renamed: the run tries the other spellings of the name | `TestARenameThatNeedsTheOtherSpellingOfTheName` |

**On real files:** every action, folders with their contents, links, refusals by the system, locked files and 5,000 files are renamed and undone in temporary folders: [disk_test.go](../../core/disk_test.go), and the same through the [CLI](../../cmd/brr/disk_test.go) and the [app's API](../../gui/disk_test.go). `mise run test:volumes` does it on disk images of APFS, Mac OS Extended, exFAT and FAT32: [volumes_test.go](../../core/volumes_test.go).

## Actions and dates

Tests in [`core/`](../../core/).

| Case | Behaviour | Test |
|---|---|---|
| Plain letters in a date format | In brackets: `[Date] YYYY` | `TestDateLayoutKeepsTextInBrackets` |
| Digits inside a longer number | Not a date: a date has a non-digit on each side | `TestDateFindSkipsAPieceOfALongerNumber` |
| A format read that lacks a part the format written asks for, such as the year | Error | `TestReformatDateNeedsThePartsItWrites` |
| `+1mo` on 31 January | The last day of February | `TestDateShiftStopsAtTheEndOfTheMonth` |
| `/` in a date format, a pad fill, an alphabet or a separator | Refused at the check | `TestTextThatNoNameCanHold`, `TestDateLayoutRefusesWhatNoNameCanHold` |
| `sanitize with: ""` | Removes what a name cannot hold; a reserved or emptied name gets `_` | `TestSanitize` |
| `decode` of `%2F` and `%00` | Left encoded | `TestDecodeKeepsWhatANameCannotHold` |
| `rename_pairs match: part` | One pass, as `replace_list`: no pair works on the result of another | `TestRenamePairs` |
| `names_from_list` | The spaces around a line are dropped. A list longer than the files is a warning, in the CLI and the app | `TestNamesFromListDropsTheSpacesAroundALine`, `TestAListLongerThanTheFilesIsAWarning` |
| A TSV field that starts with `"` | No quoting in TSV: a line is split at its tabs only | `TestATSVLineIsSplitAtItsTabsOnly` |
| Counters | `start` has 15 digits at most, `step` 9 | `TestCounterBounds` |
| `width: auto` | Counts the numbered files, per `reset_per` group | `TestAutoWidthCountsTheNumberedFiles` |
| `renumber set` | The width comes from the value: `"007"` writes `007`, and `7` on `IMG_0042` gives `IMG_7` | `TestRenumber` |
| Settings that do nothing together | Error: they conflict | `TestSettingsThatDoNothing` |
| A literal `*`, `?` or `\` in a wildcard | `\*`, `\?`, `\\` | `TestWildcardsCanBeEscaped` |
| `{column}` without a list before it | An error of the chain | `TestColumnNeedsAListBeforeIt` |
| `?` and `.` match one code point; `upper` keeps `ß`; title case turns `4K` into `4k`; `strip emoji` takes `✓ ☎` | By design: [actions.md](actions.md) | |

## CLI and config files

Tests in [`cmd/brr/`](../../cmd/brr/) and [`core/`](../../core/).

| Case | Behaviour | Test |
|---|---|---|
| `brr undo` | Says what it will undo; extra arguments are exit 2 | `TestUndoSaysWhatItWillUndo` |
| `--json` | Every line carries a `type`: `item`, `problem`, `rename`, `undo` | `TestJSONLinesSayWhatTheyAre` |
| `.` or `..` as FILE; an empty `--files-from` | Refused; "Nothing to rename." | `TestDotIsNotAFileToRename`, `TestAnEmptyListOfFiles` |
| `--` | Ends the options, also right after a flag whose value has a default | `TestTheDoubleDashEndsTheOptions`, `TestTheDoubleDashAfterAnActionWithADefault` |
| A pasted command | `$'…'`, comments and PowerShell's `&` are read; `;`, `\|`, `&`, `<` and `>` are refused | `TestPastedCommands` |
| Rules that a command cannot say, exported from the app | No command is written, and the app says why | `TestExportToACommandRefusesWhatItCannotSay` (`gui/`) |
| Decoder, schema and engine | Held together by tests. Quoted numbers and booleans, and `version: 0`, are refused | `TestSchemaAndEngineAgree`, `TestQuotedNumbersAndSwitchesAreRefused` |
| `$schema`; a JSON byte-order mark | Read | `TestSchemaKeyIsAllowedAndIgnored`, `TestJSONWithAByteOrderMark` |
| YAML merge keys | Refused with a message | `TestYAMLMergeKeysAreRefused` |
| `yes`, `no`, `012` in YAML output | Quoted | `TestYAMLQuotesWhatOlderReadersMisread` |
| One missing FILE stops the batch; of a run option given twice, the last counts; a command is written for `sh` or PowerShell, not for cmd.exe | By design | |

## Audio tags

Tests in [`core/`](../../core/) and [`gui/`](../../gui/).

| Case | Behaviour | Test |
|---|---|---|
| A song without the tag that a token asks for | The fallback is used, and it may hold tokens: `{audio.title\|{name}}`. A literal `{` in a fallback is `{{` | `TestATokenAsFallback` |
| A tag value that a name cannot hold | Such characters become `_`; zero-width spaces and direction marks are dropped. Joiners stay: scripts and emoji need them | `TestTagValuesFitAName` |
| ID3v1 next to ID3v2 | v1 fills what v2 leaves out | `TestTheOldTagFillsWhatTheNewOneLeftOut` |
| `.mp4`, `.m4r`, `.m4p` | Read as M4A | `TestM4AUnderOtherNames` |
| Tags between scans | Kept by path, size and date; they follow a rename and an undo | `TestSongTagsAreKeptBetweenScans` (`gui/`) |
| A link to a song | Renamed as the item it is; its tags are neither read nor written | `TestTagsLeaveSymbolicLinksAlone` |
| A song that another program changes while its tags are written | Left as that program made it | `TestAFileThatChangesWhileItIsCopiedIsLeftAlone` |
| Undo of written tags while the journal cannot be read, or another run is under way | The run stays, to be undone later | `TestUnreadableJournalKeepsTagUndoAvailable` (`gui/`) |
| Undo of a song that another program changed since its tags were written | The song is left as that program made it, and the undo says so | `TestAnUndoLeavesALaterEditAlone` |
| Undo after what the run kept of a song was deleted | The undo says that the song cannot be restored, and the run stays | `TestAnUndoWithoutWhatWasKeptSaysSo` |
| Undo of a run made by version 1.0 | What that version kept is read | `TestWhatBrr1KeptIsPutBack` |
| The pointer on a token | Reads the selected songs only | `TestGlimpseReadsTheSelectedSongsOnly` (`gui/`) |

## File contents

Photos, sound, videos, documents and fonts. Tests in [`core/`](../../core/); the files in [`core/testdata/`](../../core/testdata/) are written by other programs and compared with what those programs read back.

| Case | Behaviour | Test |
|---|---|---|
| A chain with no token of what a file holds, a step that is switched off, a file of another kind | No file is opened | `TestTokensOfWhatIsInsideAFile` |
| A file without the value | The token is empty; `add_date` with `source: taken` says that the file does not say when it was taken | `TestTokensOfWhatIsInsideAFile` |
| A large file | Only the parts that hold the values are read: a few reads, never the pictures or the sound | `TestVideoPicturesAreNotRead`, `TestALargePDFIsNotReadWhole`, `TestSoundAndTagsTakeFewReads` |
| A cut or damaged file, sizes and counts that lie, a file of zeros | No value that no file can mean, no endless reading; every count has a cap | `TestDamagedPictures`, `TestVideoDamaged`, `TestDamagedDocuments`, `TestDamagedFonts`, `TestDamagedSoundAndTags`, `TestPDFsMadeToMislead`, `TestDocumentZipFilesMadeToMislead` |
| A photo or a video turned on its side | Width and height are those of the picture as it is shown | `TestPicturesWrittenByOtherPrograms`, `TestVideosWrittenByOtherPrograms` |
| The date a photo was taken | The digits the camera wrote, whatever the time zone of the computer. A date that the file gives in UTC, as a video's, is turned into this computer's time | `TestDatesInsideFiles`, `TestVideoDates` |
| A title in XMP, IPTC and EXIF at once | XMP, then IPTC, then the fields Windows writes | `TestTheWordsOfAPhotoByPlace` |
| A raw photo with a small preview picture | The size is that of the photo, not of the preview | `TestTheSizeOfARawPhoto` |
| A PDF that is locked with a password | Nothing is decrypted: its pages are counted, and title and author are read only from a metadata packet that was left unlocked | `TestDocumentsWrittenByOtherPrograms` |
| A cover picture in the tags of an Ogg file | Stepped over, not read | `TestAPictureInOggTagsIsNotRead` |

## App

Tests in [`gui/`](../../gui/).

| Case | Behaviour | Test |
|---|---|---|
| The Filters panel switched off | Keeps its values, in the settings | `TestFiltersSwitchedOffKeepTheirValues` |
| A filter that hides selected items | The app says how many | `TestSelectedItemsHiddenByAFilterAreCounted` |
| A `rules.json` that cannot be read, or of a newer version | Kept as `rules.json.bak` before other rules are saved. While that copy cannot be made, the file stays as it is | `TestRulesThatCannotBeReadAreKept`, `TestFailedRulesBackupPreservesOriginalAndRetries` |
| Import of empty or unrelated text | Refused; the rules stay | `TestImportOfNoRulesIsRefused` |
| A Recipe step without its values | Skipped by the panel modes | `TestUnfilledStepsAreSkippedByThePanels` |
| The name of a recipe | 100 characters at most | `TestRecipeNameLength` |
| A number field left empty | The panel's default, not 0 | Window check |
| A long folder path in the list | Cut; the name beside it stays whole | Window check |
| A subfolder that cannot be read, with Subfolders on | The rest is listed with its new names, the footer says what could not be read, and Rename asks first. The CLI stops | `TestAnIncompleteListIsRenamedOnTheUsersWord`, `TestAFolderThatCannotBeReadLeavesTheListIncomplete`, Window check |
| A file made, renamed, edited or deleted by another program | The list shows it by itself: within a few seconds while the window is on show, at once when the window gets the keyboard, and not while it is out of sight | `TestTheFolderIsToldToHaveChangedOnDisk`, `TestAnotherCreationDateIsAChange`, window check |
| The folder on show is deleted, or is back | The list says so once, and shows the folder again when it is back | `TestAFolderThatIsGoneOrBackIsAChange` |
| The folder is read for changes while the app renames in it | They take turns: Windows does not rename a folder that is open. A rename by the app is no change of the folder | `TestTheFolderIsNotReadWhileTheAppRenames`, `TestAReadingDuringTheAppsOwnRenameIsNotAChange` |
| The folder changes while a dialog is open | The list is read once, when the dialog closes | Window check |
| Rename asked right after an edit | Takes the edit: one that still waits to be sent, and one that was sent and is not answered yet, as in a folder that is slow to read | Window check |
| The tree | A click opens a folder and only the arrow folds it. Hidden folders are listed while the Filters panel shows hidden items. A backslash is a character of a folder name. The folder shown is the one marked | `TestTheTreeShowsHiddenFoldersOnlyWhenAsked`, window check |
| The token list | Also opens inside a fallback | Window check |
| A list that opens over the page (tokens, date formats) | Stays inside the window, also where it is wider once drawn: a scroll bar that takes room of its own. Nothing in it reaches into its padding, which the WebKit of macOS 15 and earlier turns into a sideways scroll | Window check |
| The pages on macOS 13 | Plain colours; nothing newer than its web view | `TestThePagesNeedNoNewerWebViewThanMacOS13` |
| `--serve`, the development server | Answers only local names, and only a browser that opened the address itself: a cookie per run. `/api/menu` needs a folder that exists | `TestServeNeedsTheToken`, `TestMenuOfAFolderThatIsNotThere`, `TestTheDevelopmentServerAnswersOnlyToLocalNames` (`cmd/brr-gui/`) |
| Rename asks only before it writes into files or renames a list that is not complete; Reset, Clear and Import ask for no confirmation; sorting the list writes `order_by`; "Show changes only" also hides unselected rows | By design | |

## Known limits

- **On Windows a file is known by its path, type, size and date:** another file of the same size and date that takes its place is taken for it, after the preview and during a run. Windows tells the number of a file on every kind of disk only once the file is opened, and a folder is listed without opening its files. macOS and Linux also know a file by that number.
- **A moment remains between the look at a file and its rename.** A file that another program puts under the name just then is renamed in its place. When it is of another kind or size, the run does not touch it again: it is not put back with the others.
- **Undo puts the names back, whatever is under them:** a file that was replaced after the rename gets the old name too. An editor that saves by replacing the file makes it such a file, so an undo that held this against it would leave edited files with their new names.
- **After a power cut**, steps of the last second have no note in the journal and stay renamed.
- **Session lock:** scans and tag reading hold it, so cancel never fires and the window waits.
- **Changes by another program:** one to an item that the filters leave out of the list is not seen, so a new subfolder shows in the tree at the next Refresh while only files are listed. When the list is read again, the keyboard's place in it goes back to the first selected item.
- **Mac OS Extended** counts a name with its accents apart and refuses 128 `é`. The preview warns; the run fails and puts everything back.
- **exFAT and FAT on macOS** take a name of more than 127 accented letters and then list one that opens nothing. The preview warns.
- **Cherokee letters** on Mac OS Extended and FAT: `ꭰ` next to `Ꭰ` is refused as a conflict, though those disks hold both.
- A regex `\p{M}` does not strip accents from a name stored as `e` + accent: `transliterate` does.
- **Audio tags:** text marked as Latin-1 that is really UTF-8 reads as `CafÃ©`; a genre written as a bare number in FLAC or M4A is read as a genre name.
- **File contents:** a video in fragments (`moof`) gives no length; a camera that writes local time where the format asks for UTC gives a date taken that is off by this computer's offset; a RAF photo gives no size; raw photos and fonts are checked against real files by hand, and their tests are built by hand.
- **Schema and engine** differ in the places listed as `leftApart` in [`schema_test.go`](../../core/schema_test.go).
- **Windows, not verified:** PowerShell's curly quotes and empty arguments in a pasted command; drives that are not connected; the bounds of the window's size.
- **Linux, not verified:** Wayland and KDE desktops; the package's AppArmor profile; the folder dialog; the desktop's keyring. [Limits](tooling.md#linux)

## Not built

- **Progress and cancel** for scan, rename and tag reading in the app.
- **Rows after the first 3,000** cannot be seen or picked.
- **Only the first error of a run is written out.**
- List and tree: Page Up and Down, type-ahead, arrow keys in the tree, drag and drop of files, jump to conflicts, screen-reader roles, path completion.
- Described in [safety.md](safety.md): one directory read per folder, probes per folder beyond case.
- Tokens: none for track and disc totals; none in `rename_pairs` pairs or `sanitize with`.
- Lists in UTF-16 or Windows-1252: refused with a message.
- **Tests on macOS 13.** Windows, a network share and macOS 15 are tested only by the [GitHub workflows](../../README.md#on-github); Ubuntu also in a container (`mise run test:linux`).
