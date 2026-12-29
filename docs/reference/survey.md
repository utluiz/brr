# Renamer survey

What 40 renamers offer, by operation family. It is the evidence behind the [action catalogue](actions.md). Read from documentation and source code on 28 Dec 2026; no tool was run.

## Open source against closed source

- **Both have:** find and replace with regex, insert and delete by position, case, counters, dates, parent folder, name templates with tokens, name lists, photo and audio tags.
- **Closed source goes further:** stripping by character class, swapping and rearranging fields, renumbering existing numbers, reformatting and shifting dates, title-case exception lists, per-step filters, transliteration tables, scripting, online lookups, wide metadata.
- **Open source goes further:** occurrence ranges, counter formats with reset and skip, Unicode normalisation, naming-style cases (camel, snake, kebab), conflict detection with auto-fix, undo as a replayable file, editing names in a text editor or CSV.

## Matrix

| Family | Options seen | Open source | Closed source |
|---|---|---|---|
| Replace (literal, wildcard, regex) | Occurrence first, last, nth, range; whole words; anchored to start or end | Almost all. Occurrence: f2, rnr, ulr, PR, DC, Ant, Szy | All. Nth: ABFR, RN |
| Many pairs in one step | Ordered table, saved sets | Ant, DC | Offered as a replace option; tools not broken out |
| Insert, overwrite | From either end; before or after a text; every N characters | Thu, Ant, GPR, Met, Inv, Szy, pyR | AR, RN, ABFR, NM, TN; overwrite RB |
| Delete by position or range | Count, from..to, before or after a marker | Thu, Ant, GPR, Met, Szy, pyR | RN, AR, ABFR, NM, RB, RE |
| Strip by character class | Digits, letters, symbols, brackets, emoji; leading or trailing; keep only | — | RN, AR, ABFR, TN, RE |
| Trim, collapse | Whitespace, repeated symbols, duplicate words | GPR, dK, KR, Szy, pyR, dtx | see Cleaning |
| Move part | By position, text or regex | Ant, Met, mmv, pyR | AR, ABFR, RE |
| Swap, rearrange fields | Around a separator; split then `$1 … $-1` | Only through capture groups: mmv, pyR, Ant | AR, RE; RN, ABFR, SI |
| Truncate, pad | Maximum length; pad to a width | Met, dtx, f2 | ABFR, NM, RE, HZ; pad RN, AR |
| Case | Lower, upper, title, sentence, invert; custom delimiters; camel, snake, kebab; exception list | All GUIs; f2, mmv, rnr, rcli | AR, RN, ABFR, NM, RB, TN, DO, TC, HZ |
| Counter | Start, step, pad; roman, hex, letters; skip; reset per folder or extension; continue from the highest | f2, PR, KR, Thu, Ant, Met, dK, Szy, DC, bre, nom, Inv, exf | AR, RN, ABFR, NM, TN, TC, DO, RB, IV, XN, BR, FI, HZ |
| Renumber existing numbers | Nth number; add, set, pad | Pad one group: nom, f2, rcli | AR, ABFR, RE, RN |
| Random, UUID | Length, character set, unique | PR, DC, Ant, pyR, dK, rcli | RN, AR, NM, RB, TN, RE |
| Add a date | Modified, created, accessed, now, photo date; format; offset; time zone | f2, PR, Thu, KR, dK, DC, Ant, Inv, exf, Szy, pyR, rcli | ABFR, AR, NM, RB, TC, BR, IV, HZ, TN |
| Reformat or shift a date in the name | Several input formats; shift | Date parsing seen; tool not noted | RN; shift ABFR, HZ |
| Folder and file facts | Parent levels, size, item counts | f2, DC, KR, dK, Ant, Szy, pyR, rcli, exf | AR, ABFR, TC, DO, BR, RB, IV, NM, RN |
| Extension | Set, append, remove, case; detect from contents; drop a duplicate | exf, f2 (detect) | RN, AR, IV, NM, RB, RE |
| Metadata | Photo, audio, hash; video, documents, GPS, online databases | f2, PR, Thu, KR, dK, Ant, Inv, Met, exf, rcli | AR, RN, ABFR, NM, TN, RE, SI, FB, IV, XN, BR |
| Cleaning | Diacritics, transliteration, illegal characters, URL decoding, bracketed text, CamelCase | rnr, KR, Szy, f2, pyR, Ant, DC, exf, dtx, ru, prn | RN, ABFR, TN, AR, RE, SI, FB |
| Unicode normalisation | NFC, NFKC | f2, bre | — |
| New name from a template | Tokens: see below | All except rnr, ulr, dtx, mas | AR, TC, NM, DO, BR, IV, XN, FB, HZ, SI |
| Names from a list | By position; from a file or the clipboard | DC, Ant | AR, RN, ABFR, DO, RE |
| Old → new mapping | CSV or JSON; partial match; extra columns as tokens | f2, nom, bre | RN, RB, TN, AR, RE |
| Edit names in a text editor | One or two columns | ru, mas, DC | DO (edit in the preview) |
| Condition or scope per step | Name, extension or both; include and exclude patterns; act only inside matched text | f2, bre, rnr, exf, Ant, dK | AR, RN, ABFR, TN, RB, RM |
| Paired files | Files sharing a stem keep matching names | f2, Ant | ABFR, AR, DO |
| Scripting | JavaScript, Pascal, Groovy, Perl | KR, prn | AR, RM, RN, DO, FB, NM |
| Not renames | Move, copy, links, timestamps, attributes | f2, bre, KR, exf, mmv, Ant and others | AR, DO, RM, RE, BR, ABFR, TN |

**Open source:** f2, rnr, bre brename, nom nomino, prn Perl rename, ulr util-linux rename, mmv, ru renameutils, mas massren, exf ExifTool, dtx detox, PR PowerRename, Szy Szyszka, KR KRename, Thu Thunar, GPR GPRename, Met Métamorphose 2, Inv Inviska, Ant Ant Renamer, DC Double Commander, dK digiKam, pyR pyRenamer, rcli rename-cli.

**Closed source:** AR Advanced Renamer, RN ReNamer, RM Rename Master, TC Total Commander, DO Directory Opus, SI Siren, RE Rename Expert, ABFR A Better Finder Rename, NM Name Mangler, RB Renamer (renamer.com), TN Transnomino, FI Finder, BR Adobe Bridge, XN XnView MP, IV IrfanView, FB FileBot, HZ Hazel.

## How tools write tokens

| Tool | Examples |
|---|---|
| f2 | `{mtime.YYYY}`, `{%03d}`, `{id3.title}`, `{2p}` |
| PowerRename | `$YYYY`, `${start=1,padding=3}`, `${ruuidv4}` |
| Double Commander, Total Commander | `[N2:5]`, `[C]`, `[YYYY]`, `[P2]`; `[N2-5]`, `[C10+5:3]` |
| Advanced Renamer | `<Inc Nr:1:2>`, `<Word:2>`, `<Artist\|Unknown>` |
| Directory Opus | `{mp3artist}`, `{modified\|D#yyyy-MM-dd}`, `{parent2}` |
| KRename, digiKam | `$`, `###`, `[date;fmt]`; `[file]`, `###`, `[date:fmt]` |
| Szyszka, Ant Renamer | `$(NAME)`, `$(N:1:1:3)`; `%name%`, `%num%`, `%folder1%` |
| ExifTool, IrfanView | `%f`, `$Tag`; `$N`, `$T(%Y-%m-%d)` |
| rename-cli, FileBot | `{{f}}`, `{{i}}`; `{n}`, `{t.upperInitial()}` |
| Hazel, Bridge, Renamer, Transnomino, Finder | No typed syntax: token bubbles or element lists |

- Nearly every tool puts tokens in text fields. Each then needs an escape rule and a fallback for empty values.
- f2, digiKam, rename-cli, ExifTool and Advanced Renamer add modifiers per token (substring, case, padding).
- Advanced Renamer has a separator that appears only between two non-empty values, which avoids names like `Title -  - 2020`.

## Coverage

- **Thin sources:** Rename Master, Siren, Hazel, Bridge and XnView MP (closed); Métamorphose, GPRename and Inviska (open). KRename, Szyszka and pyRenamer were read from source code.
- Flexible Renamer was dropped: no documentation could be reached.
- Ant Renamer, Inviska, GPRename, Métamorphose and renameutils are GPL. Take ideas, not code.

## Sources

**Open source**

- [f2 variables](https://f2.freshman.tech/guide/how-variables-work.html), [f2 options](https://f2.freshman.tech/reference/cli-options.html), [rnr](https://github.com/ismaelgv/rnr), [brename](https://github.com/shenwei356/brename), [nomino](https://github.com/yaa110/nomino), [rename-cli](https://github.com/jhotmann/node-rename-cli)
- [Perl rename](https://manpages.debian.org/unstable/rename/file-rename.1p.en.html), [util-linux rename](https://man7.org/linux/man-pages/man1/rename.1.html), [mmv](https://manpages.debian.org/unstable/mmv/mmv.1.en.html), [renameutils](https://www.nongnu.org/renameutils/), [massren](https://github.com/laurent22/massren)
- [ExifTool renaming](https://exiftool.org/filename.html), [detox](https://manpages.debian.org/unstable/detox/detoxrc.5.en.html)
- [PowerRename](https://learn.microsoft.com/en-us/windows/powertoys/powerrename), [Double Commander](https://doublecmd.github.io/doc/en/multirename.html), [digiKam](https://docs.digikam.org/en/main_window/image_view.html), [Thunar](https://docs.xfce.org/xfce/thunar/bulk-renamer/start)
- [Szyszka](https://github.com/qarmin/szyszka), [KRename](https://github.com/KDE/krename), [Ant Renamer](https://antp.be/software/renamer/features), [pyRenamer](https://github.com/TheTimeTombs/pyRenamer), [Métamorphose](http://file-folder-ren.sourceforge.net/), [GPRename](https://en.wikipedia.org/wiki/GPRename), [Inviska](https://github.com/miroslaw-zylewicz/InviskaRename)

**Closed source**

- Advanced Renamer: [methods](https://www.advancedrenamer.com/user_guide/v4/methods), [tags](https://www.advancedrenamer.com/user_guide/v4/tags), [modifiers](https://www.advancedrenamer.com/user_guide/v4/tag_modifiers)
- ReNamer: [rules](https://www.den4b.com/wiki/ReNamer:Rules), [meta tags](https://www.den4b.com/docs/books/renamer/page/meta-tags)
- [Rename Master](https://www.joejoesoft.com/vcms/108/), [Total Commander](https://www.ghisler.ch/wiki/index.php/Multi-rename_tool), [Directory Opus](https://docs.dopus.com/doku.php?id=file_operations:renaming_files:advanced_rename), [Siren](https://www.scarabee-software.net/en/siren.html), [Rename Expert](https://www.rename-expert.com/help/overview.aspx)
- [A Better Finder Rename](https://www.publicspace.net/ABetterFinderRename/v12/index.html), Name Mangler: [actions](https://manytricks.com/namemangler/help/renaming.html), [advanced](https://manytricks.com/namemangler/help/advanced.html), [Renamer](https://renamer.com/help/English.lproj/getting_started.html), [Transnomino](https://www.transnomino.com/)
- [Finder](https://support.apple.com/guide/mac-help/rename-files-folders-and-disks-mchlp1144/mac), [Bridge walkthrough](https://cloud.wikis.utexas.edu/wiki/spaces/utldigitalstewardship/pages/43057339/Renaming%20files%20in%20batch), [XnView MP thread](https://newsgroup.xnview.com/viewtopic.php?t=45928), [IrfanView](https://www.irfanview.net/help/guida/hlp_text_patternoptions.htm), [FileBot](https://www.filebot.net/naming.html), [Hazel](https://www.noodlesoft.com/manual/hazel/attributes-actions/action-reference/using-patterns-in-actions/using-the-counter-attribute/)
