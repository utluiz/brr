A config file holds rules as text: easy to keep, to review and to run again next month, when you have forgotten how you did it.

## The format

YAML or JSON, with a list of actions that run from top to bottom.

```yaml
version: 1
actions:
  - type: replace
    find: IMG_
    with: Lisbon_
  - type: add_date
    format: YYYY-MM-DD
    at: start
  - type: extension
    mode: lower
```

```sh
brr -c job.yaml --in ~/Pictures/Lisbon          # shows what would change
brr -c job.yaml --in ~/Pictures/Lisbon --apply  # renames
```

- **`type`** names the action. Each action has its own options: [Actions](Actions).
- **Text options read [tokens](Tokens)**, such as `{date}` and `{counter:3}`.
- **No folder and no file is named in the file.** Say which files when you run it.
- **An option that brr does not know is an error**, with its line and column. Typos do not pass quietly.

The quickest way to write one: set the rules in the app and [export them](Share-Rules).

## Options every action takes

| Option | Does | Default |
|---|---|---|
| `enabled` | `false` keeps the action in the file but skips it | `true` |
| `target` | The part to edit: `name` (without the extension), `extension` or `full` | `name` |
| `only_if` | A regular expression. Files whose name, extension included, does not match skip the action | |
| `within` | A regular expression. The action edits only the text it matches | |

```yaml
actions:
  - type: add_prefix
    text: photo_
    only_if: '\.jpg$'        # 4012.jpg → photo_4012.jpg; notes.txt stays
  - type: case
    to: upper
    within: '\(.*?\)'        # report (draft) v2.txt → report (DRAFT) v2.txt
  - type: regex
    pattern: '\.(\w+)\.bak$'
    with: '.$1'
    target: full             # notes.txt.bak → notes.txt
  - type: add_suffix
    text: _old
    enabled: false           # kept for later
```

## Options for the whole file

```yaml
version: 1
select:
  include: '*.jpg;*.png'
  exclude: 'draft*'
  kind: files            # files, folders or both
  hidden: false
  recursive: true
order_by: -modified      # name, modified, created or size; "-" reverses
group_by_stem: true      # a.jpg and a.raw get the same new name
actions:
  - type: numbering
    width: 3
```

| Option | Does |
|---|---|
| `select` | Which of the items the rules apply to: the **Filters** of the app |
| `order_by` | The order counters follow |
| `group_by_stem` | Files that differ only by extension get the same new name and the same number |

## JSON

The same structure, for programs that would rather not write YAML:

```json
{
  "version": 1,
  "actions": [
    { "type": "replace", "find": "IMG_", "with": "Lisbon_" }
  ]
}
```

`brr schema` prints a JSON Schema of the format, for an editor that checks as you type.

## Positions and occurrences

Options with the same name mean the same in every action.

| Option | Takes |
|---|---|
| `at` | `start`, `end`, or a number of characters in. A negative number counts from the end |
| `occurrence` | `all`, `first`, `last`, or a number. A negative number counts from the end |
| `separator` | The text between what is added and the name. Default: `_` |
| `ignore_case` | `true` to match upper and lower case alike |
