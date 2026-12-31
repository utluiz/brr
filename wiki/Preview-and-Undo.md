Renaming 400 files in one click is only fun when it is the right click. brr gives you three safety nets.

## 1. The preview

The **New Name** column always shows what Rename would do, for every item, as you type. Nothing on disk changes until you press **Rename**.

**Only selected items are renamed.** The foot of the window keeps count: `12 items · 12 selected · 12 to rename`.

## 2. The checks

![Twelve files that would all get the same name: each one is marked Duplicate](images/problems.png)

A name that cannot be given shows in the **Status** column, and **Rename waits until it is solved**. It is all or nothing: brr never renames half a list.

| brr checks for | What happens |
|---|---|
| Two items that would get the same name | Marked **Duplicate**; brr never picks a winner |
| A name that another file already has | Stopped; brr never replaces a file |
| Characters or names a system refuses, such as `:` or `CON` on Windows | Stopped where the system refuses them, a warning elsewhere |
| An empty name, or one that is too long | Stopped |

Some things that look like problems are not, and brr handles them by itself: names that swap (`a` → `b`, `b` → `a`), a change of case only (`a.txt` → `A.txt`), a folder renamed together with what is in it.

If a rename fails part-way, for instance on a file that another program holds open, brr stops and puts the names it had changed back.

- **A file that changed since the list was made** stops the rename before it starts. brr reads the folder again, and you can rename once more.
- **A subfolder that cannot be read** is named at the foot of the window, and Rename asks before it renames the rest.

## 3. Undo

**Undo Rename** (⌘Z, or Ctrl+Z on Windows and Linux) puts every name of the last rename back. Press it again for the rename before that.

- When the rename also [wrote tags](File-Tags), the button reads **Undo Update** and the files get their old tags back too.
- After the window is closed, `brr undo` in a [terminal](Command-Line) still takes back the last rename.

## Network folders

Shares and mapped drives work like any folder, only slower: reading a big one can take a moment, and brr shows what it is busy with. The checks above hold there too.
