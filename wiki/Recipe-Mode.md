Build the rename one step at a time and watch each step work. Like cooking, minus the washing-up.

Switch with **View → Recipe** (⌘1), or the mode list at the top right.

![The window in Recipe mode: four steps above the list](images/window-recipe.png)

## Add a step

![The palette of actions, the saved recipes and the suggested steps](images/recipe-palette.png)

- **Click a button of the palette** to add a step of that kind. Point at it first to see how many names it would change.
- **Find an action…** lists every action that matches a word: try `date` or `accent`.
- **Suggested** offers steps that fit the names in the folder, such as *Extensions in lower case*. One click takes it.

| Button | Steps |
|---|---|
| **Replace** | A text, a pattern, several texts, whole names |
| **Add** | At the start, at the end, inside, the folder's name, random text |
| **Remove** | A text, from the start, from the end, characters, kinds of character, before or after, beyond a length |
| **Case** | Upper and lower case |
| **Number** | A counter, a number in the name, fill to a width |
| **Move** | A part, swap two sides, rearrange parts |
| **Clean up** | Tidy, safe characters, accents, web codes, Unicode form |
| **Date** | Add a date, rewrite a date |
| **Extension** | Change the extension |
| **New name** | From a pattern, from a list file |
| **Tags** | Write into a [tag of the file](File-Tags) |

Each step is one [action](Actions).

## Work on a step

![A Replace step with its other options open](images/recipe-step.png)

- **Steps run from top to bottom.** Drag the number to move a step, or press ↑ and ↓ on it.
- **The tick** switches a step off without removing it; **✕** removes it.
- **The chevron** opens the other options: the variants of the step, and three that every step has:

  | Option | Does |
  |---|---|
  | **Applies to** | The name, the extension, or the whole name |
  | **Only for names that match** | Other files skip this step |
  | **Only inside what matches** | The step edits only that part of the name |

- **"12 changed"** counts the names the step changes. Point at it to see the names as they are after that step; click to keep them on show.

## Filter the list

**Filter** chooses what the list shows: files or folders, a mask such as `*.pdf;*.docx`, subfolders, hidden items.

![The Filter line: files and folders, named, but not, subfolders, hidden items, pairs](images/recipe-filter.png)

## Save a recipe

**Save these steps…** keeps the steps under a name. A saved recipe sits in the **Recipes** row: one click uses it, in any folder. Recipes are plain [config files](Config-Files), so the [command line](Command-Line) runs them too.
