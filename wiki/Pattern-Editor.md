Regular expressions are powerful, and famously hard to read back a week later. The pattern editor lets you try one on your own file names before you trust it.

Open it with the **…** button beside any field that takes a regular expression.

![The pattern editor: a pattern, the names it finds, and the library below](images/pattern-editor.png)

## Try a pattern

Type in **Pattern** and the editor marks what it finds in each name, as you type. It also counts the capturing groups, which a replacement reads as `$1`, `$2`…

A pattern that cannot be read says why, and cannot be taken.

## Find one instead of writing it

| Tab | Offers |
|---|---|
| **Library** | 491 ready-made patterns, built in. Type a word such as `date`, `number` or `brackets` to search them |
| **Online** | regex101, RegExLib and iHateRegex, opened in your browser on their search page |
| **AI** | A pattern written by a model from your words: the same models and keys as [Create rules with AI](Create-Rules-with-AI) |

Click a pattern of the library to put it in the field and see it at work.

## Take it

**Use This Pattern** writes the pattern into the field you came from. **Cancel** leaves the field as it was.

## Good to know

- Patterns have the Perl-style extras: lookahead, lookbehind, named groups (`(?<year>\d{4})`, read as `${year}`).
- Text that the pattern does not match stays as it is.
- In Classic's **RegEx** panel the button hides while **Simple** is on: the field takes the wildcards `*` and `?` then.
