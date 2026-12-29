# Requirements

The original requirements for **brr**. Decisions taken since are in [decisions.md](decisions.md); the work is laid out in the [plan](plan.md).

## Product

A bulk file renamer that offers the full set of rename operations with better usability than existing tools.

## Non-functional requirements

- **Platforms:** macOS, Windows and Linux.
- **Network folders:** works in folders mounted on the machine, such as SMB or NFS shares and mapped drives.
- **Development speed:** the development loop and compilation are fast.
- **Appearance:** the GUI looks modern and as native as possible on each system.
- **Language:** low level, with a small memory footprint; Go or Rust, for example.
- **GUI framework:** flexible enough to support different kinds of components.
  - A good set of built-in components is preferred.
  - Custom components are supported.

## Functional requirements

### Core

- **The core is separate from the UI.**
  - It is driven from the command line or from a file.
  - The UI only builds the configuration.
- **The core implements a protocol:** a data structure that can be written as YAML or JSON.
  - The structure is a list of actions.
  - Each action has a type and the attributes that configure it.

### Chain of actions

Renaming is a chain of actions. Each action is a single edit, for example:

- Replace a plain string, with the wildcards `*` and `?`
- Substitute with a regular expression
- Add a prefix or a suffix
- Insert text at a position
- Remove text, a prefix or a suffix
- Remove a given number of characters

More action types can be added over time, independently of the UI.

### GUI

- **Export and import:** the GUI exports its configuration as a CLI command or as a config file, and imports it back.
- **First version:** a prototype with several actions on one screen.
  - Each action can be switched on or off individually.
  - Every checkbox and field maps to the list of actions that the core processes.
- **Later versions:** a more flexible and efficient UI, and possibly several alternative UIs on the same engine.
- **Language:** the GUI is available in English, Brazilian Portuguese and Spanish. It follows the system's language, falls back to English when the system's language is not available, and a menu switches between the languages and the system default.
- **Theme:** a menu switches between light, dark and the system default.
