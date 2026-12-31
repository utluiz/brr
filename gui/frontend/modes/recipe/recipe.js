// Recipe mode: the rules as steps, added one at a time.
//
// The palette names what a person wants to do (Replace, Add, Remove…). A
// click adds a step that already works, as one sentence with its main
// values in it. The step being worked on opens below its line: there it
// can become another kind of the same thing, and shows its other options.
// Every other step stays one line, with a badge for each option it sets.
// Under the palette the engine suggests steps for the names as they are,
// and the steps can be saved under a name: a recipe, one click to use again.
// While the pointer rests on any of these, the list shows what a click would do.
// On what a step says it changed, the list shows the names as they are after
// that step; a click there keeps them on show.
//
// The steps are the chain itself, so this page can show any chain. It
// builds its controls from the engine's catalogue (/api/actions) and
// leaves every check to the engine: see the editor that /panels.js takes.

const recipe = (() => {
  const { MAC, el, api, t, plural } = shell;
  const $ = (id) => document.getElementById(id);

  // What the palette offers. Each kind is one action of the engine: `words`
  // is its sentence, with {attribute} where a control goes; the attributes
  // it does not name show among the options. `preset` makes a new step do
  // something at once. The texts are in the app's language; a group's `id`
  // is the same in every language, and the {attribute} of a sentence too.
  const GROUPS = [
    {
      id: "Replace",
      title: t({ id: "recipe.group.replace", defaultMessage: "Replace", description: "Name of the palette's group of actions that find a text in a name and put another in its place (a verb): a button and a caption." }),
      kinds: [
        {
          type: "replace",
          name: t({ id: "recipe.kind.text", defaultMessage: "A text", description: "Kind of Replace or Remove step, a button after “Replace:” or “Remove:”: the step works on a text the user types." }),
          words: t({ id: "recipe.sentence.replace", defaultMessage: "Replace {find} with {with}", description: "Sentence of a Replace step; {find} is the field for the text to find, {with} the field for the text put in its place." }),
        },
        {
          type: "regex",
          name: t({ id: "recipe.kind.regex", defaultMessage: "A pattern", description: "Kind of Replace step, a button after “Replace:”: it replaces what a regular expression matches." }),
          words: t({ id: "recipe.sentence.regex", defaultMessage: "Replace what matches {pattern} with {with}", description: "Sentence of a Replace step; {pattern} is the field for a regular expression, {with} the field for what replaces each match." }),
        },
        {
          type: "replace_list",
          name: t({ id: "recipe.kind.replace_list", defaultMessage: "Several texts", description: "Kind of Replace step, a button after “Replace:”: it replaces several texts at once, from a list of pairs." }),
          words: t({ id: "recipe.sentence.replace_list", defaultMessage: "Replace several texts in one go", description: "Sentence of the Replace step for several texts: each text of its list of pairs is replaced with the text beside it." }),
        },
        {
          type: "rename_pairs",
          name: t({ id: "recipe.kind.rename_pairs", defaultMessage: "Whole names", description: "Kind of Replace step, a button after “Replace:”: each name is looked up in a list of old and new names." }),
          words: t({ id: "recipe.sentence.rename_pairs", defaultMessage: "Look each name up in a list of old and new names", description: "Sentence of the Replace step for whole names: a name found among the old names gets the new name beside it." }),
        },
      ],
    },
    {
      id: "Add",
      title: t({ id: "recipe.group.add", defaultMessage: "Add", description: "Name of the palette's group of actions that add text to a name (a verb): a button and a caption." }),
      kinds: [
        {
          type: "add_prefix",
          name: t({ id: "recipe.kind.add_prefix", defaultMessage: "At the start", description: "Kind of Add step, a button after “Add:”: the text goes before the name." }),
          words: t({ id: "recipe.sentence.add_prefix", defaultMessage: "Add {text} at the start", description: "Sentence of an Add step; {text} is the field for the text put before the name." }),
        },
        {
          type: "add_suffix",
          name: t({ id: "recipe.kind.add_suffix", defaultMessage: "At the end", description: "Kind of Add step, a button after “Add:”: the text goes after the name." }),
          words: t({ id: "recipe.sentence.add_suffix", defaultMessage: "Add {text} at the end", description: "Sentence of an Add step; {text} is the field for the text put after the name." }),
        },
        {
          type: "insert",
          name: t({ id: "recipe.kind.insert", defaultMessage: "Inside", description: "Kind of Add step, a button after “Add:”: the text goes at a chosen place inside the name." }),
          words: t({ id: "recipe.sentence.insert", defaultMessage: "Add {text} at the {at}", description: "Sentence of an Add step; {text} is the field for the text to add, {at} a list of places (start, end, a character position)." }),
        },
        {
          type: "add_folder_name",
          name: t({ id: "recipe.kind.add_folder_name", defaultMessage: "The folder's name", description: "Kind of Add step, a button after “Add:”: it adds the name of the folder the item is in." }),
          words: t({ id: "recipe.sentence.add_folder_name", defaultMessage: "Add the folder's name at the {at}", description: "Sentence of the Add step that adds the name of the item's folder; {at} is a list of places (start, end, a character position)." }),
        },
        {
          type: "random",
          name: t({ id: "recipe.kind.random", defaultMessage: "Random text", description: "Kind of Add step, a button after “Add:”: it adds random characters." }),
          words: t({ id: "recipe.sentence.random", defaultMessage: "Add {length} random characters at the {at}", description: "Sentence of the Add step for random text; {length} is a number field, {at} a list of places (start, end, a character position)." }),
        },
      ],
    },
    {
      id: "Remove",
      title: t({ id: "recipe.group.remove", defaultMessage: "Remove", description: "Name of the palette's group of actions that take characters or words out of a name (a verb): a button and a caption." }),
      kinds: [
        {
          type: "remove",
          name: t({ id: "recipe.kind.text", defaultMessage: "A text", description: "Kind of Replace or Remove step, a button after “Replace:” or “Remove:”: the step works on a text the user types." }),
          words: t({ id: "recipe.sentence.remove", defaultMessage: "Remove {text}", description: "Sentence of a Remove step; {text} is the field for the text to remove." }),
        },
        {
          type: "remove_prefix",
          name: t({ id: "recipe.kind.remove_prefix", defaultMessage: "From the start", description: "Kind of Remove step, a button after “Remove:”: it removes a text when the name begins with it." }),
          words: t({ id: "recipe.sentence.remove_prefix", defaultMessage: "Remove {text} from the start", description: "Sentence of a Remove step; {text} is the field for the text removed when the name begins with it." }),
        },
        {
          type: "remove_suffix",
          name: t({ id: "recipe.kind.remove_suffix", defaultMessage: "From the end", description: "Kind of Remove step, a button after “Remove:”: it removes a text when the name ends with it." }),
          words: t({ id: "recipe.sentence.remove_suffix", defaultMessage: "Remove {text} from the end", description: "Sentence of a Remove step; {text} is the field for the text removed when the name ends with it." }),
        },
        {
          type: "remove_chars",
          name: t({ id: "recipe.kind.remove_chars", defaultMessage: "Characters", description: "Kind of Remove step, a button after “Remove:”: it removes a number of characters from the start or the end of the name (a noun)." }),
          words: t({ id: "recipe.sentence.remove_chars", defaultMessage: "Remove {count} characters from the {from}", description: "Sentence of a Remove step; {count} is a number field, {from} the list “start” or “end”." }),
          preset: { count: 1 },
        },
        {
          type: "strip",
          name: t({ id: "recipe.kind.strip", defaultMessage: "Kinds of character", description: "Kind of Remove step, a button after “Remove:”: it removes all characters of chosen kinds, such as digits or symbols." }),
          words: t({ id: "recipe.sentence.strip", defaultMessage: "Remove all {class}", description: "Sentence of a Remove step; {class} is a row of buttons, each a kind of character: digits, letters, symbols, spaces and so on." }),
          preset: { class: "digits" },
        },
        {
          type: "crop",
          name: t({ id: "recipe.kind.crop", defaultMessage: "Before or after", description: "Kind of Remove step, a button after “Remove:”: it removes everything before a text, after a text, or both." }),
          words: t({ id: "recipe.sentence.crop", defaultMessage: "Remove everything before {before} and after {after}", description: "Sentence of a Remove step; {before} and {after} are fields for a text: what precedes the first and follows the second is removed." }),
        },
        {
          type: "truncate",
          name: t({ id: "recipe.kind.truncate", defaultMessage: "Beyond a length", description: "Kind of Remove step, a button after “Remove:”: it cuts off what goes beyond a number of characters." }),
          words: t({ id: "recipe.sentence.truncate", defaultMessage: "Keep at most {max} characters, cutting the {from}", description: "Sentence of the Remove step that shortens names; {max} is a number field, {from} the list “end” or “start”: the end cut off." }),
          preset: { max: 50 },
        },
      ],
    },
    {
      id: "Case",
      title: t({ id: "recipe.group.case", defaultMessage: "Case", description: "Name of the palette's action for the case of letters, upper or lower: a button that adds a Case step." }),
      kinds: [
        {
          type: "case",
          name: "",
          words: t({ id: "recipe.sentence.case", defaultMessage: "Change the case to {to}", description: "Sentence of a Case step; {to} is a list of cases, such as lower case, UPPER CASE and Title Case." }),
          preset: { to: "lower" },
        },
      ],
    },
    {
      id: "Number",
      title: t({ id: "recipe.group.number", defaultMessage: "Number", description: "Name of the palette's group of actions about numbers (a counter, a number in the name, filling with zeros): a button and a caption." }),
      kinds: [
        {
          type: "numbering",
          name: t({ id: "recipe.kind.numbering", defaultMessage: "A counter", description: "Kind of Number step, a button after “Number:”: it adds a number that counts up from one item to the next." }),
          words: t({ id: "recipe.sentence.numbering", defaultMessage: "Add a counter at the {at} from {start}, digits: {width}", description: "Sentence of a counter step; {at} is a list of places, {start} the first number, {width} the number of digits (auto or fixed)." }),
        },
        {
          type: "renumber",
          name: t({ id: "recipe.kind.renumber", defaultMessage: "A number in the name", description: "Kind of Number step, a button after “Number:”: it changes a number that the name already has." }),
          words: t({ id: "recipe.sentence.renumber", defaultMessage: "Write the {occurrence} number in the name with {width} digits, plus {add}", description: "Sentence of the step that changes a number in the name; {occurrence} is the list first, last or all, {width} and {add} number fields." }),
          preset: { width: 3 },
        },
        {
          type: "pad",
          name: t({ id: "recipe.kind.pad", defaultMessage: "Fill to a width", description: "Kind of Number step, a button after “Number:”: it fills the name up to a number of characters, with zeros for instance." }),
          words: t({ id: "recipe.sentence.pad", defaultMessage: "Fill up to {width} characters with {fill} on the {side}", description: "Sentence of the step that fills names to a width; {width} is a number field, {fill} the fill character, {side} the list “left” or “right”." }),
          preset: { width: 3 },
        },
      ],
    },
    {
      id: "Move",
      title: t({ id: "recipe.group.move", defaultMessage: "Move", description: "Name of the palette's group of actions that move parts of a name: a button that adds such a step, and a caption in it." }),
      kinds: [
        {
          type: "move_part",
          name: t({ id: "recipe.kind.move_part", defaultMessage: "A part", description: "Kind of Move step, a button after “Move:”: it moves a part of the name to another place." }),
          words: t({ id: "recipe.sentence.move_part", defaultMessage: "Move {find} to the {to}", description: "Sentence of a Move step; {find} is the field for the text to move, {to} a list of places (start, end, a character position)." }),
        },
        {
          type: "swap",
          name: t({ id: "recipe.kind.swap", defaultMessage: "Swap two sides", description: "Kind of Move step, a button after “Move:”: it swaps what is on either side of a separator." }),
          words: t({ id: "recipe.sentence.swap", defaultMessage: "Swap what is before and after {separator}", description: "Sentence of the Move step that swaps two sides; {separator} is the field for the text between them." }),
        },
        {
          type: "rearrange",
          name: t({ id: "recipe.kind.rearrange", defaultMessage: "Rearrange parts", description: "Kind of Move step, a button after “Move:”: it splits the name into parts and puts them in a new order." }),
          words: t({ id: "recipe.sentence.rearrange", defaultMessage: "Split at {split} and rebuild as {to}", description: "Sentence of the Move step that rearranges parts; {split} is the field for the separating text, {to} the field for the new order." }),
        },
      ],
    },
    {
      id: "Clean up",
      title: t({ id: "recipe.group.clean_up", defaultMessage: "Clean up", description: "Name of the palette's group of actions that tidy names (spaces, accents…): a button that adds such a step, and a caption in it." }),
      kinds: [
        {
          type: "clean",
          name: t({ id: "recipe.kind.clean", defaultMessage: "Tidy", description: "Kind of Clean up step, a button after “Clean up:”: it tidies spaces, separators and brackets (a verb)." }),
          words: t({ id: "recipe.sentence.clean", defaultMessage: "Tidy up: {trim} {collapse_spaces} {separators_to_spaces} {split_camel_case} {remove_bracketed} {duplicate_words}", description: "Sentence of the Tidy step: “Tidy up:” and then six checkboxes, one for each slot, each with a label of its own." }),
          preset: { trim: true, collapse_spaces: true },
        },
        {
          type: "sanitize",
          name: t({ id: "recipe.kind.sanitize", defaultMessage: "Safe characters", description: "Kind of Clean up step, a button after “Clean up:”: it replaces the characters that a file name cannot have." }),
          words: t({ id: "recipe.sentence.sanitize", defaultMessage: "Make the name safe for {for}, with {with} for what is not allowed", description: "Sentence of the Safe characters step; {for} is a list of systems (Windows, macOS or both), {with} the field for the replacement character." }),
        },
        {
          type: "transliterate",
          name: t({ id: "recipe.kind.transliterate", defaultMessage: "Accents", description: "Kind of Clean up step, a button after “Clean up:”: it takes the accent marks off letters, so that é becomes e." }),
          words: t({ id: "recipe.sentence.transliterate", defaultMessage: "Remove accents from letters", description: "Sentence of the Accents step, which takes the accent marks off letters, so that é becomes e." }),
        },
        {
          type: "decode",
          name: t({ id: "recipe.kind.decode", defaultMessage: "Web codes", description: "Kind of Clean up step, a button after “Clean up:”: it turns codes of web addresses, such as %20, back into characters." }),
          words: t({ id: "recipe.sentence.decode", defaultMessage: "Turn web codes such as %20 back into characters", description: "Sentence of the Web codes step, which turns the codes of web addresses back into characters; %20 is an example, not a placeholder." }),
        },
        {
          type: "unicode_normalize",
          name: t({ id: "recipe.kind.unicode_normalize", defaultMessage: "Unicode form", description: "Kind of Clean up step, a button after “Clean up:”: it stores accented letters in one standard Unicode form." }),
          words: t({ id: "recipe.sentence.unicode_normalize", defaultMessage: "Store accented letters as {form}", description: "Sentence of the Unicode form step; {form} is a list of forms: nfc, nfd, nfkc, nfkd." }),
        },
      ],
    },
    {
      id: "Date",
      title: t({ id: "recipe.group.date", defaultMessage: "Date", description: "Name of the palette's group of actions about dates (adding one, rewriting one): a button that adds such a step, and a caption in it." }),
      kinds: [
        {
          type: "add_date",
          name: t({ id: "recipe.kind.add_date", defaultMessage: "Add a date", description: "Kind of Date step, a button after “Date:”: it adds a date of the file to the name." }),
          words: t({ id: "recipe.sentence.add_date", defaultMessage: "Add the date {source} as {format} at the {at}", description: "Sentence of the Add a date step; {source} is a list of dates (last modified, created…), {format} the date format, {at} a list of places." }),
        },
        {
          type: "reformat_date",
          name: t({ id: "recipe.kind.reformat_date", defaultMessage: "Rewrite a date", description: "Kind of Date step, a button after “Date:”: it writes a date found in the name in another format." }),
          words: t({ id: "recipe.sentence.reformat_date", defaultMessage: "Write the date that is in the name as {to}", description: "Sentence of the Rewrite a date step; {to} is the field for the new date format, such as YYYY-MM-DD." }),
          preset: { to: "YYYY-MM-DD" },
        },
      ],
    },
    {
      id: "Extension",
      title: t({ id: "recipe.group.extension", defaultMessage: "Extension", description: "Name of the palette's action for the extension of a file name, such as jpg: a button that adds an Extension step." }),
      kinds: [
        {
          type: "extension",
          name: "",
          words: t({ id: "recipe.sentence.extension", defaultMessage: "Extension: {mode} {text}", description: "Sentence of an Extension step; {mode} is a list of what to do (to lower case, change to…), {text} the field for an extension." }),
          preset: { mode: "lower" },
        },
      ],
    },
    {
      id: "New name",
      title: t({ id: "recipe.group.new_name", defaultMessage: "New name", description: "Name of the palette's group of actions that give a whole new name: a button that adds such a step, and a caption in it." }),
      kinds: [
        {
          type: "template",
          name: t({ id: "recipe.kind.template", defaultMessage: "From a pattern", description: "Kind of New name step, a button after “New name:”: the name is built from a pattern of text and tokens." }),
          words: t({ id: "recipe.sentence.template", defaultMessage: "Name each item {text}", description: "Sentence of the New name step with a pattern; {text} is the field for the pattern of the new name, which may hold tokens." }),
          preset: { text: "{name}" },
        },
        {
          type: "names_from_list",
          name: t({ id: "recipe.kind.names_from_list", defaultMessage: "From a list file", description: "Kind of New name step, a button after “New name:”: the names are taken from a file, one for each item." }),
          words: t({ id: "recipe.sentence.names_from_list", defaultMessage: "Take the names from the file {file}", description: "Sentence of the New name step with a list file; {file} is the field for the path of that file." }),
        },
      ],
    },
    {
      // Not a name: what the step writes goes into the file. The list shows it under the new name.
      id: "Tags",
      title: t({ id: "recipe.group.tags", defaultMessage: "Tags", description: "Name of the palette's action that writes into the tags of music files (title, artist, track…): a button that adds such a step, and a caption in it." }),
      kinds: [
        {
          type: "set_tag",
          name: "",
          words: t({ id: "recipe.sentence.set_tag", defaultMessage: "Write {text} into the tag {field}", description: "Sentence of the Tags step, which writes into the tags of music files; {text} is the field for what is written, which may hold tokens, {field} a list of tags (Title, Artist, Track…)." }),
          preset: { field: "audio.title", text: "{name}" },
        },
      ],
    },
  ];

  // Which items the steps get: not a step of the chain, but shown like one.
  const FILTER = {
    words: t({ id: "recipe.filter.sentence", defaultMessage: "List {kind} named {include} but not {exclude} {recursive} {hidden} {group_by_stem}", description: "Sentence of the Filter line; {kind} is the list files, folders or both, {include} and {exclude} name patterns, the last three checkboxes." }),
    fields: [
      {
        name: "kind", kind: "text", enum: ["both", "files", "folders"], default: "both",
        label: t({ id: "recipe.filter.kind", defaultMessage: "What to list", description: "Tooltip and screen-reader name of the filters' dropdown that chooses files, folders or both." }),
        help: t({ id: "recipe.filter.kind", defaultMessage: "What to list", description: "Tooltip and screen-reader name of the filters' dropdown that chooses files, folders or both." }),
      },
      {
        name: "include", kind: "text", default: "", placeholder: "*",
        label: t({ id: "recipe.filter.include", defaultMessage: "Named", description: "Name that screen readers give to the field after “named” in the Filter line: the pattern a name must match to be listed." }),
        help: t({ id: "recipe.filter.include.tip", defaultMessage: "List only the names that match; several patterns are separated by ;", description: "First line of the tooltip of the filter field for a pattern that names must match to be listed, such as *.jpg; the character ; is typed as shown." }),
      },
      {
        name: "exclude", kind: "text", default: "",
        label: t({ id: "recipe.filter.exclude", defaultMessage: "But not", description: "Name that screen readers give to the field after “but not” in the Filter line: the pattern of the names to leave out." }),
        help: t({ id: "recipe.filter.exclude.tip", defaultMessage: "Leave out the names that match; several patterns are separated by ;", description: "First line of the tooltip of the field after “but not” in the Filter line: the names that match its pattern, such as *.tmp, are left out of the list; the character ; is typed as shown." }),
      },
      {
        name: "recursive", kind: "switch", default: "false",
        label: t({ id: "recipe.filter.recursive", defaultMessage: "Subfolders too", description: "Checkbox of the Filter line: the items inside subfolders are listed as well." }),
        help: t({ id: "recipe.filter.recursive.tip", defaultMessage: "List what is inside subfolders too", description: "Tooltip of the filters' checkbox that lists the items of subfolders as well." }),
      },
      {
        name: "hidden", kind: "switch", default: "false",
        label: t({ id: "recipe.filter.hidden", defaultMessage: "Hidden items too", description: "Checkbox of the Filter line: hidden files and folders are listed as well." }),
        help: t({ id: "recipe.filter.hidden.tip", defaultMessage: "List hidden items too", description: "Tooltip of the filters' checkbox that lists hidden items as well." }),
      },
      {
        name: "group_by_stem", kind: "switch", default: "false",
        label: t({ id: "recipe.filter.group_by_stem", defaultMessage: "Keep pairs together", description: "Checkbox of the filters: files that differ only by extension, such as a photo and its raw file, get the same new name." }),
        help: t({ id: "recipe.filter.group_by_stem.tip", defaultMessage: "Files that differ only by extension, such as photo.jpg and photo.raw, get the same new name", description: "Tooltip of the Keep pairs together checkbox of the filters; photo.jpg and photo.raw are example file names." }),
      },
    ],
  };

  // What every step has, whatever it does.
  const COMMON = [
    {
      name: "target", kind: "text", enum: ["name", "extension", "full"], default: "name",
      label: t({ id: "recipe.field.target", defaultMessage: "Applies to", description: "Label of a list every step has among its other options: the part of the name the step edits, as in “Applies to: the extension”." }),
      help: t({ id: "recipe.field.target.tip", defaultMessage: "The part of the name this step edits", description: "Tooltip of a step's list Applies to." }),
    },
    {
      name: "only_if", kind: "text", default: "",
      label: t({ id: "recipe.field.only_if", defaultMessage: "Only for names that match", description: "Label of a field that every step has: a regular expression follows it, and the step runs only for the names it matches." }),
      help: t({ id: "recipe.field.only_if.tip", defaultMessage: "The step runs only for the names that this regular expression matches; the others skip it", description: "First line of the tooltip of a step's field Only for names that match." }),
    },
    {
      name: "within", kind: "text", default: "",
      label: t({ id: "recipe.field.within", defaultMessage: "Only inside what matches", description: "Label of a field that every step has: a regular expression follows it, and the step edits only the part of the name it matches." }),
      help: t({ id: "recipe.field.within.tip", defaultMessage: "The step edits only the part of the name that this regular expression matches", description: "First line of the tooltip of a step's field Only inside what matches." }),
    },
  ];

  // How the page words what the engine names. Keys are "attribute",
  // "type.attribute" or, for a value, "attribute.value". What has no entry
  // is shown under the engine's own name, which no language changes.
  const LABEL = {
    ignore_case: t({ id: "recipe.field.ignore_case", defaultMessage: "Ignore case", description: "Checkbox among a step's other options: upper and lower case letters count as the same when the step looks for a text." }),
    whole_words: t({ id: "recipe.field.whole_words", defaultMessage: "Whole words", description: "Checkbox among the other options of a Replace step: the text is found only where it is a whole word." }),
    wildcards: t({ id: "recipe.field.wildcards", defaultMessage: "Wildcards * and ?", description: "Checkbox among the other options of a Replace or Remove step: in the text to find, * stands for any characters and ? for one." }),
    keep_marker: t({ id: "recipe.field.keep_marker", defaultMessage: "Keep that text", description: "Checkbox of the step that removes everything before or after a text: the text itself stays in the name." }),
    keep_only: t({ id: "recipe.field.keep_only", defaultMessage: "Keep these and remove the rest", description: "Checkbox of the step that removes kinds of character: the chosen kinds stay and all other characters are removed." }),
    chars: t({ id: "recipe.field.chars", defaultMessage: "Custom characters", description: "Label of a field of the step that removes kinds of character: the characters that the kind “custom” stands for." }),
    uppercase: t({ id: "recipe.field.uppercase", defaultMessage: "Capitals", description: "Checkbox of the numbering rule: a counter written in hex, Roman numerals or letters uses capital letters." }),
    reset_per: t({ id: "recipe.field.reset_per", defaultMessage: "Start again for each", description: "Label of a counter step's list: the counter starts again in each folder or for each extension, as in “Start again for each: folder”." }),
    on_miss: t({ id: "recipe.field.on_miss", defaultMessage: "A name not in the list", description: "Label of a list (keep, error) of the step that looks names up in a list: what happens to a name the list lacks." }),
    uuid: t({ id: "recipe.field.uuid", defaultMessage: "A UUID instead", description: "Checkbox of the Random text step: a UUID, a standard random identifier of 36 characters, is added instead of random characters." }),
    with: t({ id: "recipe.field.with", defaultMessage: "With", description: "Label of the Replace rule's field for the text that takes the place of the one found; read as Replace a With b." }),
    "sanitize.with": t({ id: "recipe.field.sanitize.with", defaultMessage: "In its place", description: "Name that screen readers give to the field of the Safe characters step for the character written in place of one not allowed." }),
    every: t({ id: "recipe.field.every", defaultMessage: "Every … characters", description: "Label of a number field of the step that adds a text inside the name: the text is added again after every so many characters." }),
    trim: t({ id: "recipe.field.trim", defaultMessage: "Spaces at the ends", description: "Checkbox after “Tidy up:” in a Tidy step: the spaces at the start and at the end of the name are removed." }),
    collapse_spaces: t({ id: "recipe.field.collapse_spaces", defaultMessage: "Repeated spaces", description: "Checkbox after “Tidy up:” in a Tidy step: several spaces in a row become one." }),
    separators_to_spaces: t({ id: "recipe.field.separators_to_spaces", defaultMessage: "_ and . to spaces", description: "Checkbox after “Tidy up:” in a Tidy step: underscores and dots become spaces." }),
    split_camel_case: t({ id: "recipe.field.split_camel_case", defaultMessage: "Split JoinedWords", description: "Checkbox after “Tidy up:” in a Tidy step: a space is put between words written together, so MyFileName becomes My File Name." }),
    remove_bracketed: t({ id: "recipe.field.remove_bracketed", defaultMessage: "Text in brackets", description: "Checkbox after “Tidy up:” in a Tidy step: text in round, square or curly brackets is removed, with the brackets." }),
    duplicate_words: t({ id: "recipe.field.duplicate_words", defaultMessage: "Repeated words", description: "Checkbox after “Tidy up:” in a Tidy step: a word that repeats the word before it is removed." }),
    "move_part.at": t({ id: "recipe.field.move_part.at", defaultMessage: "Starting at", description: "Label of a list of the step that moves a part of the name: where the characters to move begin (start, or a character position)." }),
    "move_part.count": t({ id: "recipe.field.move_part.count", defaultMessage: "Characters instead of a text", description: "Label of a number field of the step that moves a part of the name: it moves this many characters, instead of a text." }),
    "set_tag.match": t({ id: "recipe.field.set_tag.match", defaultMessage: "Only where the name matches", description: "Label of a field of the Tags step; a regular expression follows it: the tag is written only into files whose name matches it, and $1 in the text is what its first brackets found." }),
    "set_tag.field": t({ id: "recipe.field.set_tag.field", defaultMessage: "Tag", description: "Name that screen readers give to the list of tags (Title, Artist, Track…) in the Tags step: the tag of the music file that is written." }),
    "insert.at": t({ id: "recipe.field.insert.at", defaultMessage: "Place", description: "Name that screen readers give to the list after “at the” in the step adding a text inside the name: start, end or a position." }),
    // The other attributes read in English as the engine names them; an entry gives them words in every language.
    add: t({ id: "recipe.field.add", defaultMessage: "Add", description: "Name that screen readers give to the field after “plus” in the step that changes a number in the name: the amount added to it." }),
    after: t({ id: "recipe.field.after", defaultMessage: "After", description: "Label of a step's text field: the step works after this text (it adds there, puts a part there, or removes what follows)." }),
    alphabet: t({ id: "recipe.field.alphabet", defaultMessage: "Alphabet", description: "Label of a field of a counter or Random text step: the symbols or characters used when the option “custom” is chosen." }),
    at: t({ id: "recipe.field.at", defaultMessage: "At", description: "Label of a step's field for a place in the name: where something is added, or how many characters are skipped before removing." }),
    before: t({ id: "recipe.field.before", defaultMessage: "Before", description: "Label of a step's text field: the step works before this text (it adds there, puts a part there, or removes what precedes)." }),
    class: t({ id: "recipe.field.class", defaultMessage: "Class", description: "Name that screen readers give to the row of buttons after “Remove all”: the kinds (classes) of character to remove." }),
    column: t({ id: "recipe.field.column", defaultMessage: "Column", description: "Label of a number field of the step taking names from a list file: the column of a CSV or TSV file holding the names." }),
    count: t({ id: "recipe.field.count", defaultMessage: "Count", description: "Count: how many (a noun); name that screen readers give to the number field in “Remove … characters from the …”." }),
    delimiters: t({ id: "recipe.field.delimiters", defaultMessage: "Delimiters", description: "Label of a field of the Case step: the characters that separate one word from the next." }),
    exceptions: t({ id: "recipe.field.exceptions", defaultMessage: "Exceptions", description: "Label of a field of the Case step: words always written exactly as typed here, such as CD or iPad." }),
    file: t({ id: "recipe.field.file", defaultMessage: "File", description: "Label of a step's field for the path of a list file, from which the step reads names." }),
    fill: t({ id: "recipe.field.fill", defaultMessage: "Fill", description: "Fill: the character to fill with (a noun); name that screen readers give to that field in the step filling a name to a width." }),
    find: t({ id: "recipe.field.find", defaultMessage: "Find", description: "Find: look for (a verb); name that screen readers give to the field for the text a step replaces or moves." }),
    for: t({ id: "recipe.field.for", defaultMessage: "For", description: "Name that screen readers give to the list after “safe for” in the Safe characters step: the system whose rules the name follows." }),
    form: t({ id: "recipe.field.form", defaultMessage: "Form", description: "Name that screen readers give to the list of Unicode forms (nfc, nfd, nfkc, nfkd) in the Unicode form step." }),
    format: t({ id: "recipe.field.format", defaultMessage: "Format", description: "Label of a field for the way a value is written (noun): a date, such as YYYY-MM-DD, or the number of a counter (decimal, hex, roman…)." }),
    from: t({ id: "recipe.field.from", defaultMessage: "From", description: "Label of a step's field: the formats a date in the name is read from; for screen readers, also the end counted or cut from." }),
    length: t({ id: "recipe.field.length", defaultMessage: "Length", description: "Name that screen readers give to the number field of the Random text step: how many random characters are added." }),
    levels: t({ id: "recipe.field.levels", defaultMessage: "Levels", description: "Label of a number field of the rule that adds the folder's name: how many folders above the item give their names." }),
    match: t({ id: "recipe.field.match", defaultMessage: "Match", description: "Match: compare a name with the list (a verb); label of a list (whole, part) of the step that looks names up in a list." }),
    max: t({ id: "recipe.field.max", defaultMessage: "Max", description: "Name that screen readers give to the number field after “Keep at most”: the most characters a name keeps." }),
    mode: t({ id: "recipe.field.mode", defaultMessage: "Mode", description: "Label of a step's list of ways to work: what to do with the extension, or how a line of a list file is used." }),
    occurrence: t({ id: "recipe.field.occurrence", defaultMessage: "Occurrence", description: "Label of a step's list (all, first, last, a number): which of the matches of a text the step works on." }),
    offset: t({ id: "recipe.field.offset", defaultMessage: "Move the date by", description: "Label of a field of the Add a date step; an amount of time follows it, such as +1d or -2h: the date is moved by that much before it is written." }),
    overwrite: t({ id: "recipe.field.overwrite", defaultMessage: "Overwrite", description: "Checkbox of the step that adds a text inside the name: the text is written over the characters there instead of pushing them along." }),
    pairs: t({ id: "recipe.field.pairs", defaultMessage: "Pairs", description: "Caption of a step's list of pairs, each an old text or name and the new one beside it." }),
    pattern: t({ id: "recipe.field.pattern", defaultMessage: "Pattern", description: "Label of a step's field for a regular expression: what a Replace step looks for, or what separates the parts to rearrange." }),
    repeat: t({ id: "recipe.field.repeat", defaultMessage: "Repeat", description: "Label of a number field of a counter step: how many items in a row get each number." }),
    seed: t({ id: "recipe.field.seed", defaultMessage: "Seed", description: "Label of a number field of the Random text step: changing it gives other random characters." }),
    separator: t({ id: "recipe.field.separator", defaultMessage: "Separator", description: "Label of a field for the text between what a rule adds (a date, a number, the folder's name) and the name, or between two parts that are swapped." }),
    set: t({ id: "recipe.field.set", defaultMessage: "Set", description: "Set: give a value (a verb); label of a field of the step that changes a number in the name: the number written instead." }),
    shift: t({ id: "recipe.field.shift", defaultMessage: "Move the date by", description: "Label of a field of the Rewrite a date step; an amount of time follows it, such as +1d: the date is moved by that much before it is written." }),
    side: t({ id: "recipe.field.side", defaultMessage: "Side", description: "Name that screen readers give to the list (left, right) of the step that fills a name to a width: the side that is filled." }),
    skip: t({ id: "recipe.field.skip", defaultMessage: "Skip", description: "Skip: leave out (a verb); label of a field of a counter step: the numbers the counter never uses, such as 5-7,13." }),
    small_words: t({ id: "recipe.field.small_words", defaultMessage: "Small words", description: "Label of a field of the Case step: words that Title Case keeps in lower case, such as a, of, the." }),
    source: t({ id: "recipe.field.source", defaultMessage: "Source", description: "Name that screen readers give to the list of dates in the Add a date step: which date of the file is used." }),
    split: t({ id: "recipe.field.split", defaultMessage: "Split", description: "Name that screen readers give to the field after “Split at” in the step that rearranges parts: the text that separates the parts." }),
    start: t({ id: "recipe.field.start", defaultMessage: "Start", description: "Label of a number field of the numbering rule: the number the first item gets (noun, not the verb)." }),
    step: t({ id: "recipe.field.step", defaultMessage: "Step", description: "Label of a number field of the numbering rule: how much the number grows from one item to the next; it is not a step of a recipe." }),
    text: t({ id: "recipe.field.text", defaultMessage: "Text", description: "Name that screen readers give to a step's field for the text it adds, removes or sets." }),
    timezone: t({ id: "recipe.field.timezone", defaultMessage: "Timezone", description: "Label of a list (local, utc) of the Add a date step: the time zone the date is written in." }),
    to: t({ id: "recipe.field.to", defaultMessage: "To", description: "Name that screen readers give to a step's field for what it changes or moves to: a case, a place, an order, a date format." }),
    where: t({ id: "recipe.field.where", defaultMessage: "Where", description: "Label of a step's list: where in the name a text must be to be replaced, or where characters are removed." }),
    width: t({ id: "recipe.field.width", defaultMessage: "Width", description: "Name that screen readers give to a step's field for a number of digits, or of characters to reach." }),
  };
  const OPTION = {
    "kind.both": t({ id: "recipe.option.kind.both", defaultMessage: "files and folders", description: "Option completing “List …” in the Filter line: files and folders are both listed." }),
    "target.name": t({ id: "recipe.option.target.name", defaultMessage: "the name", description: "Option of a step's Applies to list: the step edits the name without its extension." }),
    "target.extension": t({ id: "recipe.option.target.extension", defaultMessage: "the extension", description: "Option of a step's Applies to list: the step edits only the extension." }),
    "target.full": t({ id: "recipe.option.target.full", defaultMessage: "the whole name", description: "Option of a step's Applies to list: the step edits the name and its extension as one text." }),
    "source.modified": t({ id: "recipe.option.source.modified", defaultMessage: "last modified", description: "Option completing “Add the date …” in the Add a date step: the date the file was last modified." }),
    "source.created": t({ id: "recipe.option.source.created", defaultMessage: "created", description: "Option completing “Add the date …” in the Add a date step: the date the file was created." }),
    "source.accessed": t({ id: "recipe.option.source.accessed", defaultMessage: "last opened", description: "Option completing “Add the date …” in the Add a date step: the date the file was last opened." }),
    "source.now": t({ id: "recipe.option.source.now", defaultMessage: "of today", description: "Option completing “Add the date …” in the Add a date step: today's date." }),
    "source.taken": t({ id: "recipe.option.source.taken", defaultMessage: "the photo or video was taken", description: "Option completing “Add the date …” in the Add a date step: the date a photo or a video was taken, read from inside the file." }),
    // The tags a step writes: the engine names each as the token that reads it.
    ...Object.fromEntries(Object.entries(shell.TAGS).map(([field, name]) => [`field.${field}`, name])),
    "to.lower": t({ id: "recipe.option.to.lower", defaultMessage: "lower case", description: "Option of the Case step's list, written in small letters as an example of itself: the name is written in lower case." }),
    "to.upper": t({ id: "recipe.option.to.upper", defaultMessage: "UPPER CASE", description: "Option of the Case step's list, written in capitals as an example of itself: the name is written in capital letters." }),
    "to.title": t({ id: "recipe.option.to.title", defaultMessage: "Title Case", description: "Option of the Case rule, written as an example of itself: every word starts with a capital." }),
    "to.sentence": t({ id: "recipe.option.to.sentence", defaultMessage: "Sentence case", description: "Option of the Case rule, written as an example of itself: only the first letter of the name is a capital." }),
    "to.invert": t({ id: "recipe.option.to.invert", defaultMessage: "iNVERTED", description: "Option of the Case step's list, written as an example of itself: upper case becomes lower case and the other way round." }),
    "to.first_letter": t({ id: "recipe.option.to.first_letter", defaultMessage: "First letters raised", description: "Option of the Case step's list: the first letter of each word becomes a capital and the other letters stay as they are." }),
    "to.camel": "camelCase", "to.pascal": "PascalCase", "to.snake": "snake_case", "to.kebab": "kebab-case",
    "mode.lower": t({ id: "recipe.option.mode.lower", defaultMessage: "to lower case", description: "Option after “Extension:” in an Extension step: the extension is put in lower case." }),
    "mode.upper": t({ id: "recipe.option.mode.upper", defaultMessage: "to upper case", description: "Option after “Extension:” in an Extension step: the extension is put in upper case." }),
    "mode.set": t({ id: "recipe.option.mode.set", defaultMessage: "change to", description: "Option after “Extension:” in an Extension step: the extension becomes the one typed in the field after it." }),
    "mode.append": t({ id: "recipe.option.mode.append", defaultMessage: "add another", description: "Option after “Extension:” in an Extension step: the extension typed in the field after it is added behind the one the name has." }),
    "mode.remove": t({ id: "recipe.option.mode.remove", defaultMessage: "remove it", description: "Option after “Extension:” in an Extension step: the extension is taken off the name." }),
    "mode.dedupe": t({ id: "recipe.option.mode.dedupe", defaultMessage: "remove a repeated one", description: "Option after “Extension:” in an Extension step: an extension written twice, as in a.jpg.JPG, is kept once." }),
    "mode.diacritics": t({ id: "recipe.option.mode.diacritics", defaultMessage: "accents", description: "Only option of the Mode list of the Accents step: accents are what the step takes off letters." }),
    "for.both": t({ id: "recipe.option.for.both", defaultMessage: "Windows and macOS", description: "Option completing “Make the name safe for …” in the Safe characters step: the name follows the rules of both systems." }),
    "for.windows": "Windows", "for.macos": "macOS",
    // The other values read in English as the engine names them; an entry gives them words in every language.
    "kind.files": t({ id: "recipe.option.kind.files", defaultMessage: "files", description: "Option completing “List …” in the Filter line: only files are listed." }),
    "kind.folders": t({ id: "recipe.option.kind.folders", defaultMessage: "folders", description: "Option completing “List …” in the Filter line: only folders are listed." }),
    "at.start": t({ id: "recipe.option.place.start", defaultMessage: "start", description: "Option naming a place in a step's sentence: the start of the name, as in “Add a counter at the start”." }),
    "at.end": t({ id: "recipe.option.place.end", defaultMessage: "end", description: "Option naming a place in a step's sentence: the end of the name, as in “Add a counter at the end”." }),
    "to.start": t({ id: "recipe.option.place.start", defaultMessage: "start", description: "Option naming a place in a step's sentence: the start of the name, as in “Add a counter at the start”." }),
    "to.end": t({ id: "recipe.option.place.end", defaultMessage: "end", description: "Option naming a place in a step's sentence: the end of the name, as in “Add a counter at the end”." }),
    "from.start": t({ id: "recipe.option.place.start", defaultMessage: "start", description: "Option naming a place in a step's sentence: the start of the name, as in “Add a counter at the start”." }),
    "from.end": t({ id: "recipe.option.place.end", defaultMessage: "end", description: "Option naming a place in a step's sentence: the end of the name, as in “Add a counter at the end”." }),
    "where.anywhere": t({ id: "recipe.option.where.anywhere", defaultMessage: "anywhere", description: "Option of a step's Where list: the text is replaced, or the characters removed, wherever they are in the name." }),
    "where.start": t({ id: "recipe.option.where.start", defaultMessage: "start", description: "Option of the Where list of a Replace step, read as “Where: start”: the text is replaced only where the name begins with it." }),
    "where.end": t({ id: "recipe.option.where.end", defaultMessage: "end", description: "Option of the Where list of a Replace step, read as “Where: end”: the text is replaced only where the name ends with it." }),
    "where.leading": t({ id: "recipe.option.where.leading", defaultMessage: "leading", description: "Option of the Where list of the step that removes kinds of character: only the ones the name begins with are removed." }),
    "where.trailing": t({ id: "recipe.option.where.trailing", defaultMessage: "trailing", description: "Option of the Where list of the step that removes kinds of character: only the ones the name ends with are removed." }),
    "occurrence.first": t({ id: "recipe.option.occurrence.first", defaultMessage: "first", description: "Option of a step's Occurrence list: of several matches of a text, or several numbers in a name, the step works on the first." }),
    "occurrence.last": t({ id: "recipe.option.occurrence.last", defaultMessage: "last", description: "Option of a step's Occurrence list: of several matches of a text, or several numbers in a name, the step works on the last." }),
    "occurrence.all": t({ id: "recipe.option.occurrence.all", defaultMessage: "all", description: "Option of a step's Occurrence list: the step works on every match of a text, or on every number in a name." }),
    "width.auto": t({ id: "recipe.option.width.auto", defaultMessage: "auto", description: "Option of the digits list in a counter step's sentence: the counter gets as many digits as its largest number needs." }),
    "side.left": t({ id: "recipe.option.side.left", defaultMessage: "left", description: "Option completing “Fill up to … characters with … on the …”: the fill characters go on the left of the name." }),
    "side.right": t({ id: "recipe.option.side.right", defaultMessage: "right", description: "Option completing “Fill up to … characters with … on the …”: the fill characters go on the right of the name." }),
    "mode.replace": t({ id: "recipe.option.mode.replace", defaultMessage: "replace", description: "Option of the Mode list of the step that takes names from a list file: a line of the file replaces the name (a verb)." }),
    "mode.prefix": t({ id: "recipe.option.mode.prefix", defaultMessage: "prefix", description: "Option of the Mode list of the step that takes names from a list file: a line of the file goes before the name." }),
    "mode.suffix": t({ id: "recipe.option.mode.suffix", defaultMessage: "suffix", description: "Option of the Mode list of the step that takes names from a list file: a line of the file goes after the name." }),
    "format.decimal": t({ id: "recipe.option.format.decimal", defaultMessage: "decimal", description: "Option of the Format list of a counter step: the counter is written in ordinary decimal numbers." }),
    "format.hex": t({ id: "recipe.option.format.hex", defaultMessage: "hex", description: "Option of the Format list of a counter step: the counter is written as a hexadecimal number, such as 1f." }),
    "format.octal": t({ id: "recipe.option.format.octal", defaultMessage: "octal", description: "Option of the Format list of a counter step: the counter is written in base 8." }),
    "format.binary": t({ id: "recipe.option.format.binary", defaultMessage: "binary", description: "Option of the Format list of a counter step: the counter is written in base 2, with 0 and 1." }),
    "format.roman": t({ id: "recipe.option.format.roman", defaultMessage: "roman", description: "Option of the Format list of a counter step: the counter is written in Roman numerals, such as iv." }),
    "format.letters": t({ id: "recipe.option.format.letters", defaultMessage: "letters", description: "Option of the Format list of a counter step: the counter is written with letters: a, b, c and so on." }),
    "format.custom": t({ id: "recipe.option.format.custom", defaultMessage: "custom", description: "Option of the Format list of a counter step: the counter is written with the symbols typed in the field Alphabet." }),
    "reset_per.none": t({ id: "recipe.option.reset_per.none", defaultMessage: "none", description: "Option of the list Start again for each, of a counter step: the counter never starts again." }),
    "reset_per.folder": t({ id: "recipe.option.reset_per.folder", defaultMessage: "folder", description: "Option of the list Start again for each, of a counter step: the counter starts again in each folder." }),
    "reset_per.extension": t({ id: "recipe.option.reset_per.extension", defaultMessage: "extension", description: "Option of the list Start again for each, of a counter step: the counter starts again for each extension." }),
    "chars.alphanumeric": t({ id: "recipe.option.chars.alphanumeric", defaultMessage: "alphanumeric", description: "Option of a Random text step's list of characters to draw from: letters and digits." }),
    "chars.digits": t({ id: "recipe.option.chars.digits", defaultMessage: "digits", description: "Option among sets of characters: the digits 0 to 9, as what a random text is drawn from or a kind of character to remove." }),
    "chars.letters": t({ id: "recipe.option.chars.letters", defaultMessage: "letters", description: "Option among sets of characters: letters, as what a random text is drawn from or as a kind of character to remove." }),
    "chars.hex": t({ id: "recipe.option.chars.hex", defaultMessage: "hex", description: "Option of a Random text step's list of characters to draw from: the hexadecimal digits, 0 to 9 and a to f." }),
    "chars.custom": t({ id: "recipe.option.chars.custom", defaultMessage: "custom", description: "Option among sets of characters: the characters the user types, to draw a random text from or to remove from names." }),
    "timezone.local": t({ id: "recipe.option.timezone.local", defaultMessage: "local", description: "Option of the Timezone list of the Add a date step: the date is written in the computer's own time zone." }),
    "match.whole": t({ id: "recipe.option.match.whole", defaultMessage: "whole", description: "Option of the Match list of the step that looks names up in a list: an old name must be the item's whole name." }),
    "match.part": t({ id: "recipe.option.match.part", defaultMessage: "part", description: "Option of the Match list of the step that looks names up in a list: an old name may be just part of a name." }),
    "on_miss.keep": t({ id: "recipe.option.on_miss.keep", defaultMessage: "keep", description: "Option of the list “A name not in the list”: such a name stays as it is (a verb)." }),
    "on_miss.error": t({ id: "recipe.option.on_miss.error", defaultMessage: "error", description: "Option of the list “A name not in the list”: such a name is reported as an error (a noun)." }),
    "class.digits": t({ id: "recipe.option.chars.digits", defaultMessage: "digits", description: "Option among sets of characters: the digits 0 to 9, as what a random text is drawn from or a kind of character to remove." }),
    "class.letters": t({ id: "recipe.option.chars.letters", defaultMessage: "letters", description: "Option among sets of characters: letters, as what a random text is drawn from or as a kind of character to remove." }),
    "class.upper": t({ id: "recipe.option.class.upper", defaultMessage: "upper", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: upper-case letters." }),
    "class.lower": t({ id: "recipe.option.class.lower", defaultMessage: "lower", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: lower-case letters." }),
    "class.symbols": t({ id: "recipe.option.class.symbols", defaultMessage: "symbols", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: symbols, such as punctuation and signs." }),
    "class.brackets": t({ id: "recipe.option.class.brackets", defaultMessage: "brackets", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: the brackets ( ) [ ] { } < >." }),
    "class.spaces": t({ id: "recipe.option.class.spaces", defaultMessage: "spaces", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: spaces." }),
    "class.emoji": t({ id: "recipe.option.class.emoji", defaultMessage: "emoji", description: "One of the buttons after “Remove all” that choose the kinds of character to remove: emoji." }),
    "class.custom": t({ id: "recipe.option.chars.custom", defaultMessage: "custom", description: "Option among sets of characters: the characters the user types, to draw a random text from or to remove from names." }),
  };
  // A place or a count is a word or a number: the words, and what the number is called.
  const NAMED = { at: ["start", "end"], to: ["start", "end"], occurrence: ["first", "last", "all"], width: ["auto"] };
  const OTHER = {
    at: t({ id: "recipe.option.place.other", defaultMessage: "character…", description: "Option of a list of places in a step, after “start” and “end”: it shows a number field for a position counted in characters." }),
    to: t({ id: "recipe.option.place.other", defaultMessage: "character…", description: "Option of a list of places in a step, after “start” and “end”: it shows a number field for a position counted in characters." }),
    occurrence: t({ id: "recipe.option.other", defaultMessage: "number…", description: "Option of a step's list of words, such as Occurrence: it shows a number field, for the second match for instance." }),
    width: t({ id: "recipe.option.width.other", defaultMessage: "fixed…", description: "Option of the digits list in a counter step's sentence, beside “auto”: it shows a number field for a fixed number of digits." }),
  };
  const WIDTH = {
    separator: "short", fill: "short", "sanitize.with": "short", chars: "short", delimiters: "short", split: "short",
    from: "long", only_if: "long", within: "long", pattern: "long", exceptions: "long", small_words: "long", file: "long", "template.text": "long", skip: "long",
  };
  // What a field reads besides plain text: a mark at its end says so, .* or *?, and its tooltip what the mark is.
  // The engine says itself which fields read a regular expression. A text to find reads wildcards while the
  // option Wildcards of its step is on, and plain text while it is off.
  const READS = { "filter.include": "wildcards", "filter.exclude": "wildcards", only_if: "regex", within: "regex" };
  const SAYS = {
    regex: t({ id: "recipe.reads.regex", defaultMessage: ".* marks a regular expression: . stands for any character, .* for any text, \\d for a digit, ^ for the start and $ for the end", description: "Second line of the tooltip of a field that reads a regular expression; such a field shows the mark .* at its end. The characters ., .*, \\d, ^ and $ are typed as shown." }),
    wildcards: t({ id: "recipe.reads.wildcards", defaultMessage: "*? marks wildcards: * stands for any text and ? for one character", description: "Second line of the tooltip of a field that reads wildcards; such a field shows the mark *? at its end. The characters * and ? are typed as shown." }),
    plain: t({ id: "recipe.reads.plain", defaultMessage: "Read as typed. For * and ?, switch on “{option}” among the step's other options", description: "Second line of the tooltip of a step's field for a text to find, while the text is taken character by character; {option} is the label of the checkbox that makes * and ? wildcards." }, { option: LABEL.wildcards }),
  };
  // An example of what a field takes, shown in it while it is empty.
  const EXAMPLE = {
    offset: "+1d", shift: "+1d", skip: "5-7,13", exceptions: "CD, iPad",
    small_words: t({ id: "recipe.example.small_words", defaultMessage: "a, an, of, the", description: "Example shown in the empty Small words field of the Case step: a few short words of the language that a title keeps in lower case, separated by commas." }),
    regex: t({ id: "recipe.example.regex", defaultMessage: "regular expression", description: "Shown in an empty field that reads a regular expression, in place of an example: it says what to type there." }),
  };
  // The fields that hold one date format: they get the list of formats to pick from, as Format in Classic has.
  // Not the formats a date is read from: that field holds several.
  const CHOICES = { "add_date.format": "date-formats", "reformat_date.to": "date-formats" };
  // The kinds of character that strip knows: the engine takes them as one text.
  const SETS ={ "strip.class": ["digits", "letters", "upper", "lower", "symbols", "brackets", "spaces", "emoji", "custom"] };

  let ui;                 // what /panels.js gives: edited(), select(), layout
  let specs = {};         // the engine's actions, by type
  let steps = [];         // { key, type, on, values }: values holds only what differs from the defaults
  const filter = { key: 0, filter: true, type: "filter", on: true, values: {}, shown: false };
  let keys = 0;
  let active = null;      // the key of the step that is open
  let restored = false;   // the steps were just read: the engine says which of them wait
  let last = null;        // the engine's last answer
  let offered = "";       // the suggestions on show: they are left alone while they stay the same
  let saved = [];         // the saved recipes: { name, chain, problem }
  let current = "";       // the saved recipe that the steps are: the engine says so with each answer
  let origin = "";        // the recipe the steps came from: the name offered when they are saved again
  let back = null;        // { text, title, run }: the way back, after a click replaced the steps or deleted a recipe
  let naming = false;     // the name of a new recipe is being typed
  let old = null;         // the answer that was there when a recipe was used or saved: it says nothing of it
  let parts = null;       // the nodes of the recipes' row
  let pills = "";         // the recipes on show: they are left alone while they stay the same
  let looking = null;     // the chip whose glimpse is asked for, or on show
  let still = null;       // where the pointer was at the last click: what slides under it there was not pointed at
  let pinned = null;      // the key of the step whose names stay on show: the list is as it is after that step
  let pinnedAt = null;    // the engine's answer those names were asked for

  const words = (name) => String(name).replace(/_/g, " ");
  const capital = (s) => s.charAt(0).toUpperCase() + s.slice(1);
  const kinds = new Map(GROUPS.flatMap((group) => group.kinds.map((kind) => [kind.type, { group, kind }])));

  /** The kind a step is shown as. An action the palette does not know still gets a sentence. */
  function kindOf(step) {
    if (step.filter) return FILTER;
    const known = kinds.get(step.type)?.kind;
    if (known) return known;
    const spec = specs[step.type];
    if (!spec) return { words: t({ id: "recipe.sentence.unknown", defaultMessage: "Unknown step “{type}”", description: "Sentence shown on the line of a step whose action the app does not know; {type} is the action's identifier, such as replace." }, { type: step.type }) };
    const primary = spec.fields.find((f) => f.primary);
    return { words: `${capital(spec.help)}${primary ? ` {${primary.name}}` : ""}` };
  }

  /** A step's attributes, each with the page's words for it. */
  function fieldsOf(step) {
    const raw = step.filter ? FILTER.fields : [...(specs[step.type]?.fields || []), ...COMMON];
    const wild = raw.some((f) => f.name === "wildcards");
    return raw.map((f) => {
      const own = `${step.type}.${f.name}`;
      const reads = f.regex ? "regex" : wild && f.primary ? (step.values.wildcards === true ? "wildcards" : "plain") : READS[own] || READS[f.name] || "";
      return {
        ...f, reads, help: [f.help, SAYS[reads]].filter(Boolean).join("\n"),
        label: f.label || LABEL[own] || LABEL[f.name] || capital(words(f.name)), width: WIDTH[own] || WIDTH[f.name] || "", set: SETS[own], choices: CHOICES[own],
        placeholder: f.placeholder || EXAMPLE[own] || EXAMPLE[f.name] || (reads === "regex" ? EXAMPLE.regex : ""),
      };
    });
  }

  const optionText = (field, value) => OPTION[`${field.name}.${value}`] || words(value);

  // ----------------------------------------------------------------- values --

  function defaultOf(field) {
    if (field.kind === "switch") return field.default === "true";
    if (field.kind === "pairs") return [];
    if (field.kind === "number") return field.default === "" || field.default == null ? "" : Number(field.default);
    return field.default ?? "";
  }

  const get = (step, field) => (field.name in step.values ? step.values[field.name] : defaultOf(field));
  const same = (a, b) => (Array.isArray(a) ? a.length === 0 : String(a) === String(b));

  function set(step, field, value) {
    if (field.kind === "number" || field.kind === "value") {
      value = String(value).trim();
      if (value === "") value = undefined;
      else if (/^-?\d+$/.test(value)) value = Number(value);
    }
    if (value === undefined || same(value, defaultOf(field))) delete step.values[field.name];
    else step.values[field.name] = value;
    settle();
    refresh(step);
    ui.edited();
  }

  // --------------------------------------------------------------- controls --

  function option(value, text) {
    const o = el("option", "", text);
    o.value = value;
    return o;
  }

  function named(node, field) {
    node.title = field.help || "";
    node.setAttribute("aria-label", field.label);
    node.dataset.name = field.name;
    return node;
  }

  function control(step, field) {
    const value = get(step, field);
    if (field.kind === "switch") {
      const box = el("label", "check");
      const input = el("input");
      input.type = "checkbox";
      input.checked = value === true;
      input.addEventListener("change", () => set(step, field, input.checked));
      box.append(input, field.label);
      box.title = field.help || "";
      box.dataset.name = field.name;
      return box;
    }
    if (field.kind === "pairs") return pairsControl(step, field);
    if (field.kind === "value") return valueControl(step, field);
    if (field.set) return setControl(step, field);
    if (field.enum) {
      const select = el("select");
      // A value the engine does not list, or none yet, is shown as it is.
      if (!field.enum.includes(value)) select.append(option(value, value === "" ? t({ id: "recipe.option.empty", defaultMessage: "choose…", description: "First entry of a step's list that has no value yet: it asks the user to pick one." }) : value));
      for (const v of field.enum) select.append(option(v, optionText(field, v)));
      select.value = value;
      select.addEventListener("change", () => set(step, field, select.value));
      return named(select, field);
    }
    const input = el("input", field.width);
    input.type = field.kind === "number" ? "number" : "text";
    if (field.kind === "number") {
      if (field.min != null) input.min = field.min;
      if (field.max != null) input.max = field.max;
    }
    input.value = value;
    input.placeholder = field.placeholder || "";
    input.spellcheck = false;
    input.autocomplete = "off";
    if (field.tokens) input.dataset.tokens = "yes";
    input.addEventListener("input", () => set(step, field, input.value));
    named(input, field);
    if (field.choices) return choicesControl(step, field, input);
    if (field.path && ui.native) return fileControl(step, field, input);
    return field.reads ? ui.reads(input, field.reads, () => patternUse(step, field)) : input;
  }

  /** What the pattern editor is told of a step's field for a regular expression: see reads in /panels.js. */
  function patternUse(step, field) {
    const whole = field.name === "only_if"; // tried on the whole name, whatever the step edits
    return {
      target: whole ? "full" : step.values.target || "name",
      use: whole ? "only_if" : field.name === "within" ? "within" : step.type === "regex" ? "replace" : "split",
      ignoreCase: !whole && field.name !== "within" && step.values.ignore_case === true,
    };
  }

  /** A text with a list to pick from, such as a date format: the field, and the button that shows the list. */
  function choicesControl(step, field, input) {
    const box = ui.choices(input, field.choices);
    // The list opens under the field while the button is still down. The step opens first:
    // opened once the button is let go, as a step is, it would move the field from over its list.
    if (box !== input) box.addEventListener("mousedown", (e) => { if (e.target.closest("button")) activate(step.key); }, true);
    return box;
  }

  /** The path of a file: the field, and a button that asks the system for the file. */
  function fileControl(step, field, input) {
    const box = el("span", "value");
    const browse = el("button", "", t({ id: "recipe.file.browse", defaultMessage: "Browse…", description: "Button beside a step's field for the path of a list file: it opens the system's dialog to choose that file." }));
    browse.type = "button";
    browse.title = t({ id: "recipe.file.browse.tip", defaultMessage: "Choose the file", description: "Tooltip of the Browse… button beside a step's field for the path of a list file." });
    browse.addEventListener("click", async () => {
      const { path } = await api("pick-file", { from: input.value });
      if (!path) return;
      input.value = path;
      set(step, field, path);
      input.focus();
    });
    box.append(input, browse);
    return box;
  }

  /** A word or a number, such as "end" or 3: a list of the words, and a number field for the rest. */
  function valueControl(step, field) {
    const box = el("span", "value");
    const pick = el("select"), number = el("input");
    number.type = "number";
    number.setAttribute("aria-label", t({ id: "recipe.value.number.aria", defaultMessage: "{label}: number", description: "Name that screen readers give to the number field beside a step's list of words; {label} is the label of that list, such as Occurrence." }, { label: field.label }));
    const known = [...(NAMED[field.name] || [])];
    const value = String(get(step, field));
    if (!known.includes(value) && !/^-?\d+$/.test(value) && value !== "") known.push(value);
    for (const v of known) pick.append(option(v, optionText(field, v)));
    pick.append(option("#", OTHER[field.name] || t({ id: "recipe.option.other", defaultMessage: "number…", description: "Option of a step's list of words, such as Occurrence: it shows a number field, for the second match for instance." })));
    const isWord = known.includes(value);
    pick.value = isWord ? value : "#";
    number.hidden = isWord;
    if (!isWord) number.value = value;
    pick.addEventListener("change", () => {
      number.hidden = pick.value !== "#";
      if (pick.value !== "#") { set(step, field, pick.value); return; }
      if (number.value === "") number.value = 1;
      set(step, field, number.value);
      number.focus();
    });
    number.addEventListener("input", () => set(step, field, number.value));
    box.append(named(pick, field), number);
    box.dataset.name = field.name;
    return box;
  }

  /** Several words out of a few: each is a switch. */
  function setControl(step, field) {
    const box = el("span", "set");
    const chosen = () => String(get(step, field)).split(",").map((s) => s.trim()).filter(Boolean);
    for (const v of field.set) {
      const button = el("button", "", optionText(field, v));
      button.type = "button";
      button.setAttribute("aria-pressed", chosen().includes(v));
      button.addEventListener("click", () => {
        const next = chosen().includes(v) ? chosen().filter((x) => x !== v) : [...chosen(), v];
        button.setAttribute("aria-pressed", next.includes(v));
        set(step, field, field.set.filter((x) => next.includes(x)).join(","));
      });
      box.append(button);
    }
    return named(box, field);
  }

  /** A list of two texts. There is always an empty line to write the next pair in. */
  function pairsControl(step, field) {
    const box = el("div", "pairs");
    const line = (from = "", to = "") => {
      const row = el("div", "pair");
      const a = el("input"), b = el("input");
      a.type = b.type = "text";
      a.value = from;
      b.value = to;
      a.placeholder = t({ id: "recipe.pairs.old.hint", defaultMessage: "old", description: "Placeholder of the first field of each pair in a step's list of pairs: the text or name to look for." });
      b.placeholder = t({ id: "recipe.pairs.new.hint", defaultMessage: "new", description: "Placeholder of the second field of each pair in a step's list of pairs: the text or name that takes its place." });
      a.spellcheck = b.spellcheck = false;
      if (field.tokens) a.dataset.tokens = b.dataset.tokens = "yes";
      a.setAttribute("aria-label", t({ id: "recipe.pairs.old.aria", defaultMessage: "Old text", description: "Name that screen readers give to the first field of each pair in a step's list of pairs: what to look for." }));
      b.setAttribute("aria-label", t({ id: "recipe.pairs.new.aria", defaultMessage: "New text", description: "Name that screen readers give to the second field of each pair in a step's list of pairs: what to put in its place." }));
      row.append(a, el("span", "arrow", "→"), b);
      return row;
    };
    const read = () => [...box.children].map((row) => [row.children[0].value, row.children[2].value]).filter(([a, b]) => a !== "" || b !== "");
    const spare = () => {
      const end = box.lastElementChild;
      if (!end || end.children[0].value !== "" || end.children[2].value !== "") box.append(line());
    };
    for (const [from, to] of get(step, field)) box.append(line(from, to));
    spare();
    box.addEventListener("input", () => { spare(); set(step, field, read()); });
    box.dataset.name = field.name;
    box.title = field.help || "";
    return box;
  }

  // ------------------------------------------------------------------ steps --

  const nodeOf = (step) => $("steps").querySelector(`:scope > [data-key="${step.key}"]`);
  const shown = () => (filter.shown ? [filter, ...steps] : steps);

  /** The sentence of a step: its words, with a control where an attribute is named. */
  function sentence(step, kind, fields, used) {
    const line = el("span", "sentence");
    kind.words.split(/\{(\w+)\}/).forEach((part, i) => {
      if (i % 2) {
        const field = fields.find((f) => f.name === part);
        if (!field) return;
        used.add(part);
        line.append(control(step, field));
        return;
      }
      const text = part.trim();
      if (!text) return;
      if (i) { line.append(el("span", "word", text)); return; }
      const space = text.indexOf(" ");
      line.append(el("b", "word", space < 0 ? text : text.slice(0, space)));
      if (space >= 0) line.append(el("span", "word", text.slice(space + 1)));
    });
    return line;
  }

  /** What shows while a step is worked on: the kinds it can be, and its other options. */
  function more(step, fields, used) {
    const box = el("div", "more");
    const group = kinds.get(step.type)?.group;
    if (group && group.kinds.length > 1) {
      const line = el("div", "kinds");
      const segments = el("span", "segments");
      segments.setAttribute("role", "radiogroup");
      segments.setAttribute("aria-label", t({ id: "recipe.step.kinds.aria", defaultMessage: "Kind of {group}", description: "Name that screen readers give to the buttons that choose the kind of an open step; {group} is the group's name, such as Replace." }, { group: group.title }));
      for (const kind of group.kinds) {
        const button = el("button", "", kind.name);
        button.type = "button";
        button.setAttribute("role", "radio");
        button.setAttribute("aria-checked", kind.type === step.type);
        button.title = capital(specs[kind.type]?.help || "");
        button.addEventListener("click", () => retype(step, kind));
        segments.append(button);
      }
      line.append(el("span", "caption", `${group.title}:`), segments);
      box.append(line);
    }
    const rest = fields.filter((f) => !used.has(f.name));
    if (rest.length) {
      const options = el("div", "options");
      for (const field of rest) {
        const node = control(step, field);
        if (field.kind === "switch") {
          node.classList.add("option");
          options.append(node);
          continue;
        }
        const wrap = el(field.kind === "pairs" ? "div" : "label", field.kind === "pairs" ? "option wide" : "option");
        wrap.title = field.help || "";
        wrap.append(el("span", "caption", field.label), node);
        options.append(wrap);
      }
      box.append(options);
    }
    if (fields.some((f) => f.tokens)) {
      // The tokens are listed where they are typed: see /tokens.js.
      const line = el("p", "hint");
      // {brace} is where the brace goes, in bold: a language may put it elsewhere.
      const [head, tail] = t({ id: "recipe.step.tokens.note", defaultMessage: "Type {brace} in a text to pick a token: the date, a counter, a song's title…", description: "Hint under an open step whose fields read tokens; {brace} is where the character { shows, in bold." }).split(/\{brace\}/);
      line.append(head, el("b", "", "{"), tail || "");
      box.append(line);
    }
    return box;
  }

  function renderStep(step) {
    const kind = kindOf(step), fields = fieldsOf(step), used = new Set();
    const li = el("li", step.filter ? "step fixed" : "step");
    li.dataset.key = step.key;
    const row = el("div", "row");
    const grip = el("button", "grip");
    grip.type = "button";
    grip.title = t({ id: "recipe.step.grip.tip", defaultMessage: "Drag to move this step, or press ↑ and ↓. Steps run from top to bottom.", description: "Tooltip of a step's number, the handle at the start of its line that moves the step up or down." });
    const on = el("input", "on");
    on.type = "checkbox";
    on.checked = step.on;
    on.title = t({ id: "recipe.step.on.tip", defaultMessage: "Switch this step off without removing it", description: "Tooltip of the checkbox at the start of a step's line: unchecked, the step stays in the list and does nothing." });
    on.setAttribute("aria-label", t({ id: "recipe.step.on.aria", defaultMessage: "Step in use", description: "Name that screen readers give to the checkbox at the start of a step's line, which switches the step on or off." }));
    on.hidden = !!step.filter;
    const open = el("button", "open");
    open.type = "button";
    open.title = t({ id: "recipe.step.open.tip", defaultMessage: "Show or hide the other options of this step", description: "Tooltip of the button on a step's line that opens or closes the step." });
    open.setAttribute("aria-label", t({ id: "recipe.step.open.aria", defaultMessage: "Other options", description: "Name that screen readers give to the button on a step's line that opens or closes the step's other options." }));
    const x = el("button", "x", "✕");
    x.type = "button";
    x.title = step.filter
      ? t({ id: "recipe.filter.remove.tip", defaultMessage: "List every item again", description: "Tooltip of the ✕ button of the Filter line: the filter goes away and every item is listed." })
      : t({ id: "recipe.step.remove.tip", defaultMessage: "Remove this step", description: "Tooltip of the ✕ button at the end of a step's line, which deletes the step." });
    x.setAttribute("aria-label", x.title);
    const result = el(step.filter ? "span" : "button", "result");
    row.append(grip, on, sentence(step, kind, fields, used), el("span", "badges"), result, open, x);
    li.append(row, more(step, fields, used));
    if (!step.filter) {
      result.type = "button";
      glimpses(result, () => (pinned === step.key ? null : upTo(step)));
      result.addEventListener("click", () => { if (pinned === step.key) unpin(); else pin(step); });
    }

    on.addEventListener("change", () => { step.on = on.checked; refresh(step); ui.edited(); });
    x.addEventListener("click", () => remove(step));
    open.addEventListener("click", () => activate(active === step.key ? null : step.key));
    row.addEventListener("click", (e) => { if (!e.target.closest("input, select, button, label")) activate(step.key); });
    li.addEventListener("focusin", (e) => {
      if (e.target !== open && e.target !== x && e.target !== grip && e.target !== result) wantActive(step.key);
    });
    li.addEventListener("keydown", (e) => { if (e.key === "Escape" && active === step.key) activate(null); });
    if (!step.filter) drags(step, li, grip);
    return li;
  }

  /** Moving a step: drag its number, or press the arrow keys on it. */
  function drags(step, li, grip) {
    grip.addEventListener("pointerdown", (down) => {
      if (down.button !== 0) return;
      down.preventDefault();
      const list = $("steps");
      li.classList.add("dragging");
      const move = (e) => {
        // Let go while another button is down, the left button gives no pointerup:
        // the web view sends a move that names the button. The step is dropped there.
        if (e.button === 0) { up(); return; }
        const others = [...list.children].filter((n) => n !== li && !n.classList.contains("fixed"));
        const next = others.find((n) => {
          const r = n.getBoundingClientRect();
          return e.clientY < r.top + r.height / 2;
        });
        if (next) { if (li.nextElementSibling !== next) list.insertBefore(li, next); } else if (list.lastElementChild !== li) list.append(li);
      };
      const up = () => {
        document.removeEventListener("pointermove", move);
        document.removeEventListener("pointerup", up);
        document.removeEventListener("pointercancel", up);
        li.classList.remove("dragging");
        const order = [...list.children].map((n) => Number(n.dataset.key));
        const was = steps.map((s) => s.key).join();
        steps.sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key));
        number();
        if (steps.map((s) => s.key).join() !== was) ui.edited();
      };
      document.addEventListener("pointermove", move);
      document.addEventListener("pointerup", up);
      document.addEventListener("pointercancel", up);
    });
    grip.addEventListener("keydown", (e) => {
      const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
      const i = steps.indexOf(step), j = i + by;
      if (!by || j < 0 || j >= steps.length) return;
      e.preventDefault();
      [steps[i], steps[j]] = [steps[j], steps[i]];
      renderSteps();
      grip.focus();
      ui.edited();
    });
  }

  /** Shows the steps. A step that is on the page already keeps its controls, and so the cursor. */
  function renderSteps() {
    const list = $("steps");
    const old = new Map([...list.children].map((li) => [Number(li.dataset.key), li]));
    list.replaceChildren(...shown().map((step) => old.get(step.key) || renderStep(step)));
    shown().forEach(refresh);
    number();
  }

  function number() {
    steps.forEach((step, i) => { nodeOf(step).querySelector(".grip").textContent = i + 1; });
    for (const li of $("steps").children) {
      const open = Number(li.dataset.key) === active;
      li.classList.toggle("active", open);
      li.querySelector(".open").setAttribute("aria-expanded", open);
    }
    const at = steps.findIndex((step) => step.key === pinned);
    steps.forEach((step, i) => {
      const li = nodeOf(step);
      li.classList.toggle("upto", i === at);
      li.classList.toggle("later", at >= 0 && i > at); // not in the names on show
      li.querySelector(".result").setAttribute("aria-pressed", i === at);
    });
    $("empty").hidden = shown().length > 0;
    $("filter").setAttribute("aria-pressed", filter.shown);
  }

  /** The line of a step that is closed says which other options it sets. */
  function refresh(step) {
    const li = nodeOf(step);
    if (!li) return;
    li.classList.toggle("off", !step.on);
    // What a field reads can change with an option of its step: its mark and its tooltip follow.
    for (const field of fieldsOf(step)) {
      const input = li.querySelector(`.reads > [data-name="${field.name}"]`);
      if (!input || input.parentElement.dataset.reads === field.reads) continue;
      input.parentElement.dataset.reads = field.reads;
      input.title = field.help;
    }
    const inLine = new Set([...kindOf(step).words.matchAll(/\{(\w+)\}/g)].map((m) => m[1]));
    const badges = li.querySelector(".badges");
    badges.replaceChildren();
    for (const field of fieldsOf(step)) {
      if (inLine.has(field.name) || !(field.name in step.values)) continue;
      const value = step.values[field.name];
      const name = field.label.toLowerCase();
      const text = field.kind === "switch" ? (value ? name : t({ id: "recipe.step.badge.off", defaultMessage: "not {name}", description: "Badge on a closed step's line for a checkbox option switched off; {name} is its label in lower case, as in “not ignore case”." }, { name }))
        : field.kind === "pairs" ? plural(
          value.length,
          { id: "recipe.step.badge.pairs.one", defaultMessage: "{n} pair", description: "Singular of the badge on a closed step's line that counts its pairs of old and new text; {n} is the number of pairs." },
          { id: "recipe.step.badge.pairs.many", defaultMessage: "{n} pairs", description: "Plural of the badge on a closed step's line that counts its pairs of old and new text; {n} is the number of pairs." },
        )
        : `${name}: ${field.enum || field.kind === "value" ? optionText(field, value) : value}`;
      const badge = el("span", "badge", text);
      badge.title = text;
      badges.append(badge);
    }
  }

  function focusFirst(step) {
    const li = nodeOf(step);
    const field = li.querySelector('.sentence input[type="text"], .sentence input[type="number"]') || li.querySelector(".more input[type='text']") || li.querySelector(".sentence select");
    li.scrollIntoView({ block: "nearest" });
    field?.focus();
    field?.select?.();
  }

  function add(kind) {
    const step = { key: ++keys, type: kind.type, on: true, values: { ...(kind.preset || {}) } };
    steps.push(step);
    active = step.key;
    renderSteps();
    focusFirst(step);
    ui.edited();
  }

  function remove(step) {
    if (step.filter) {
      filter.shown = false;
      filter.values = {};
    } else {
      steps = steps.filter((s) => s !== step);
    }
    if (active === step.key) active = null;
    renderSteps();
    ui.edited();
  }

  // --------------------------------------------------------------- a glimpse --
  // While the pointer rests on something that a click would add or use, or
  // the keyboard is on it, the list shows what it would do. Nothing changes:
  // the engine only tries the steps.

  /** The chain with one more step. */
  function plus(step) {
    const chain = ui.chain();
    chain.actions.push(step);
    return chain;
  }

  /** `what` gives the chain that a click on the node makes, and the words to lead with; or nothing. */
  function glimpses(node, what) {
    let timer = null, asked = false;
    const rest = (e) => {
      // After a click the chips move, and another may come under the pointer: that is not pointing at it.
      if (e.type !== "focus" && still && e.clientX === still.x && e.clientY === still.y) return;
      if (asked) return;
      asked = true;
      timer = setTimeout(() => look(node, what), 200);
    };
    const leave = () => {
      clearTimeout(timer);
      asked = false;
      if (looking !== node) return;
      looking = null;
      if (pinned == null) ui.glimpse(null); else showPinned();
    };
    for (const type of ["pointerenter", "pointermove", "focus"]) node.addEventListener(type, rest);
    for (const type of ["pointerleave", "blur", "click"]) node.addEventListener(type, leave);
  }

  async function look(node, what) {
    if (!node.isConnected || !last) return;
    const tried = what();
    // Steps that cannot run show nothing new, whatever is added to them. Fewer of them may run.
    if (!tried || (!tried.after && last.problems.some((p) => p.severity === "error"))) return;
    looking = node;
    const reply = await api("glimpse", { chain: tried.chain });
    // The pointer moved on, the list changed, or the step still needs a value: nothing to show.
    if (looking !== node || reply.failed || reply.revision !== last.revision) return;
    if (tried.after) {
      ui.glimpse(after(tried, reply));
      return;
    }
    if (reply.waiting) return;
    const lead = tried.lead;
    ui.glimpse({
      names: reply.names,
      bad: !!reply.problem,
      text: reply.problem ? t({ id: "recipe.footer.glimpse.problem", defaultMessage: "{lead}: it would not work. {problem}", description: "Footer text while pointing at a step or recipe that would not work; {lead} is “With this step” or the like, {problem} what is wrong." }, { lead, problem: reply.problem })
        : !reply.changes ? t({ id: "recipe.footer.glimpse.none", defaultMessage: "{lead}: no name would change", description: "Footer text while pointing at a step or recipe that would change no name; {lead} is “With this step” or the like." }, { lead })
          : reply.all ? plural(
            reply.changes,
            { id: "recipe.footer.glimpse.unselected.one", defaultMessage: "{lead}: {n} name would change, once the items are selected", description: "Singular of the footer text while pointing, with no item selected; {lead} is “With this step” or the like, {n} the number of names." },
            { id: "recipe.footer.glimpse.unselected.many", defaultMessage: "{lead}: {n} names would change, once the items are selected", description: "Plural of the footer text while pointing, with no item selected; {lead} is “With this step” or the like, {n} the number of names." },
            { lead },
          )
            : plural(
              reply.changes,
              { id: "recipe.footer.glimpse.changes.one", defaultMessage: "{lead}: {n} name would change", description: "Singular of the footer text while pointing at a step or recipe; {lead} is “With this step” or the like, {n} the number of names." },
              { id: "recipe.footer.glimpse.changes.many", defaultMessage: "{lead}: {n} names would change", description: "Plural of the footer text while pointing at a step or recipe; {lead} is “With this step” or the like, {n} the number of names." },
              { lead },
            ),
    });
  }

  // ------------------------------------------------- the names after a step --
  // What a step says it changed is also a way to look: with the pointer on
  // it the list shows the names as they are after that step, the steps
  // below it left out. A click keeps them on show, through every change,
  // until another click. Rename waits meanwhile: it gives the final names.

  /** The chain up to a step, and the number of that step. */
  function upTo(step) {
    const chain = ui.chain();
    const after = steps.indexOf(step) + 1;
    chain.actions.length = after;
    return { chain, after };
  }

  /** The engine's answer about the chain up to a step, for the list. */
  function after(tried, reply) {
    const stuck = !!reply.problem && !reply.names.length; // the steps do not run; two names alike halfway is no fault
    const where = { n: tried.after, total: steps.length };
    return {
      names: reply.names.map(({ id, to, from_marks, to_marks }) => ({ id, to, from_marks, to_marks })),
      bad: stuck,
      status: t({ id: "recipe.list.status.after", defaultMessage: "After step {n}", description: "Shown in the Status column of each row while the list shows the names as they are after a step; {n} is that step's number." }, where),
      text: stuck ? t({ id: "recipe.footer.after.problem", defaultMessage: "The names after step {n} of {total} cannot be shown. {problem}", description: "Footer text when the steps up to one cannot run; {n} is that step's number, {total} the number of steps, {problem} the reason." }, { ...where, problem: reply.problem })
        : reply.changes ? t({ id: "recipe.footer.after.names", defaultMessage: "The names after step {n} of {total}", description: "Footer text while the list shows the names as they are after a step; {n} is that step's number, {total} the number of steps." }, where)
          : t({ id: "recipe.footer.after.final", defaultMessage: "The names after step {n} of {total}: the final ones already", description: "Footer text when the names after a step are already the final ones; {n} is that step's number, {total} the number of steps." }, where),
    };
  }

  function pin(step) {
    pinned = step.key;
    number();
    showPinned();
  }

  function unpin() {
    if (pinned == null) return;
    pinned = pinnedAt = null;
    number();
    ui.glimpse(null);
  }

  /** Asks for the names after the pinned step. They are asked again with each answer of the engine. */
  async function showPinned() {
    const step = steps.find((s) => s.key === pinned);
    if (!step || !last) { unpin(); return; }
    const tried = upTo(step);
    pinnedAt = last.revision;
    const reply = await api("glimpse", { chain: tried.chain });
    if (pinned !== step.key || reply.failed || reply.revision !== last.revision) return;
    ui.glimpse({ ...after(tried, reply), held: true, back: { text: t({ id: "recipe.footer.after.back", defaultMessage: "Show the final names", description: "Link beside the footer text “The names after step …”: the list goes back to the names after the last step." }), run: unpin } });
  }

  /** The steps the engine suggests for the names as they stand. A click adds one, ready and closed. */
  function suggest(ideas) {
    const now = JSON.stringify(ideas);
    if (now === offered) return;
    offered = now;
    const bar = $("ideas");
    bar.replaceChildren(el("span", "caption", t({ id: "recipe.suggested.caption", defaultMessage: "Suggested", description: "Caption before the row of steps that the app suggests, under the palette." })));
    for (const idea of ideas) {
      const chip = el("button", "chip idea", idea.label);
      chip.type = "button";
      chip.title = t({ id: "recipe.suggested.tip", defaultMessage: "Add this step. For example: {example}", description: "Tooltip of a suggested step; {example} is one name before and after the step, as in “IMG_1.jpg → 1.jpg”." }, { example: idea.example });
      chip.addEventListener("click", () => {
        chip.remove(); // taken: the engine's next answer leaves it out
        offered = "";
        bar.hidden = bar.children.length < 2;
        const { type, enabled, ...values } = idea.step;
        const step = { key: ++keys, type, on: true, values };
        steps.push(step);
        renderSteps();
        const li = nodeOf(step);
        li.classList.add("fresh"); // it lights up for a moment, to show where it went
        li.addEventListener("animationend", () => li.classList.remove("fresh"), { once: true });
        li.scrollIntoView({ block: "nearest" });
        ui.edited();
      });
      glimpses(chip, () => ({ lead: t({ id: "recipe.footer.lead.step", defaultMessage: "With this step", description: "Start of the footer text shown while pointing at a palette button or a suggested step, as in “With this step: 3 names would change”." }), chain: plus(idea.step) }));
      bar.append(chip);
    }
    bar.hidden = !ideas.length;
  }

  // ---------------------------------------------------------- saved recipes --
  // The session keeps each recipe as a config file. Using one is an edit
  // like any other: its chain takes the place of the steps and is sent.

  /** What a recipe does, in a few words. */
  function outline(chain) {
    const names = (chain.actions || []).map(({ type }) => {
      const found = kinds.get(type);
      if (!found) return words(type);
      return found.kind.name && found.group.kinds.length > 1 ? `${found.group.title} (${found.kind.name.toLowerCase()})` : found.group.title;
    });
    return plural(
      names.length,
      { id: "recipe.saved.outline.one", defaultMessage: "{n} step: {steps}", description: "Singular of the summary of a saved recipe, put in its tooltip; {n} is the number of steps, {steps} the name of its step." },
      { id: "recipe.saved.outline.many", defaultMessage: "{n} steps: {steps}", description: "Plural of the summary of a saved recipe, put in its tooltip; {n} is the number of steps, {steps} their names, separated by commas." },
      { steps: names.join(", ") },
    );
  }

  function pill(recipe) {
    const is = recipe.name === current;
    const node = el("span", is ? "kept current" : "kept");
    node.dataset.name = recipe.name;
    const use = el("button", "chip", recipe.name);
    use.type = "button";
    use.disabled = !!recipe.problem;
    if (is) use.setAttribute("aria-current", "true");
    node.title = recipe.problem ? t({ id: "recipe.saved.broken.tip", defaultMessage: "This recipe cannot be used. {problem}", description: "Tooltip of a saved recipe that cannot be clicked; {problem} is a sentence that says why." }, { problem: recipe.problem })
      : is ? t({ id: "recipe.saved.current.tip", defaultMessage: "The steps are this recipe. {outline}", description: "Tooltip of the saved recipe that the steps on show are; {outline} is its summary, as in “2 steps: Replace (a text), Case”." }, { outline: capital(outline(recipe.chain)) })
        : t({ id: "recipe.saved.use.tip", defaultMessage: "Use this recipe in place of the steps. {outline}", description: "Tooltip of a saved recipe, which a click puts in place of the steps; {outline} is the recipe's summary, such as “1 step: Case”." }, { outline: capital(outline(recipe.chain)) });
    use.addEventListener("click", () => take(recipe));
    glimpses(use, () => (recipe.name === current ? null : { lead: t({ id: "recipe.footer.lead.recipe", defaultMessage: "With “{name}”", description: "Start of the footer text shown while pointing at a saved recipe; {name} is the recipe's name, as in “With “Photos”: 3 names would change”." }, { name: recipe.name }), chain: recipe.chain }));
    const drop = el("button", "forget", "✕");
    drop.type = "button";
    drop.title = t({ id: "recipe.saved.delete.tip", defaultMessage: "Delete the recipe “{name}”", description: "Tooltip of the ✕ button beside a saved recipe; {name} is the recipe's name." }, { name: recipe.name });
    drop.setAttribute("aria-label", drop.title);
    drop.addEventListener("click", () => forget(recipe));
    node.append(use, drop);
    return node;
  }

  /** Shows the saved recipes, the offer to save the steps, and the way back. */
  function shelf() {
    if (!parts) return;
    if (current) origin = current; else if (!steps.length) origin = "";
    if (!steps.length) naming = false;
    const now = JSON.stringify([saved, current]);
    if (now !== pills) {
      pills = now;
      const held = document.activeElement?.closest?.(".kept")?.dataset.name;
      parts.list.replaceChildren(...saved.map(pill));
      if (held != null) [...parts.list.children].find((node) => node.dataset.name === held)?.querySelector(".chip:enabled")?.focus();
    }
    parts.offer.hidden = naming || !steps.length || !!current;
    parts.form.hidden = !naming;
    parts.undo.hidden = !back;
    if (back) {
      parts.undo.textContent = back.text;
      parts.undo.title = back.title;
    }
    $("saved").hidden = !saved.length && parts.offer.hidden && !naming && !back;
  }

  /** Puts a recipe's steps in the place of those here. Steps that are saved nowhere can be had back. */
  function take(recipe) {
    if (recipe.name === current) return;
    const was = ui.chain();
    back = !empty() && !current
      ? {
        text: t({ id: "recipe.saved.back.steps", defaultMessage: "Steps from before", description: "Button in the row of recipes after a recipe took the place of steps that were not saved: it puts those steps back." }),
        title: t({ id: "recipe.saved.back.steps.tip", defaultMessage: "Put back the steps that “{name}” took the place of", description: "Tooltip of the button Steps from before; {name} is the name of the recipe that took the place of the steps." }, { name: recipe.name }),
        run: () => { current = ""; ui.load(was); },
      }
      : null;
    old = last?.revision;
    current = recipe.name;
    naming = false;
    ui.load(structuredClone(recipe.chain));
  }

  /** Saves a chain under a name. The reply says what the engine has against it. */
  async function store(name, chain) {
    const reply = await api("recipes/save", { name, chain });
    if (reply.failed) return { wrong: reply.error || t({ id: "recipe.saved.failed", defaultMessage: "That did not work.", description: "Error shown beside the field for a recipe's name when saving the recipe fails and no reason is known." }) };
    saved = reply.recipes;
    return { name: reply.name };
  }

  async function forget(recipe) {
    const reply = await api("recipes/delete", { name: recipe.name });
    saved = reply.failed ? (await api("recipes")).recipes || [] : reply.recipes;
    if (current === recipe.name) current = "";
    back = reply.failed || !recipe.chain ? null : {
      text: t({ id: "recipe.saved.back.recipe", defaultMessage: "Put back “{name}”", description: "Button in the row of recipes right after a recipe is deleted: it saves that recipe again; {name} is the recipe's name." }, { name: recipe.name }),
      title: t({ id: "recipe.saved.back.recipe.tip", defaultMessage: "The recipe was deleted. This keeps it after all", description: "Tooltip of the button Put back “…”, shown right after a recipe is deleted." }),
      run: async () => {
        await store(recipe.name, recipe.chain);
        shelf();
        ui.edited(); // the engine's next answer says whether the steps are this recipe
      },
    };
    shelf();
  }

  /** The row of the recipes: the saved ones, "Save these steps…" with its name field, and the way back. */
  function shelfStart() {
    const list = el("span", "list");
    const offer = el("button", "chip save", t({ id: "recipe.saved.offer", defaultMessage: "Save these steps…", description: "Button in the row of recipes: it opens a field to name the steps on show and save them as a recipe." }));
    offer.type = "button";
    offer.title = t({ id: "recipe.saved.offer.tip", defaultMessage: "Keep these steps as a recipe, to use again with one click", description: "Tooltip of the button Save these steps…." });
    const form = el("form", "naming");
    const name = el("input");
    name.type = "text";
    name.placeholder = t({ id: "recipe.saved.name.hint", defaultMessage: "Name of the recipe", description: "Placeholder, and name for screen readers, of the field where the name of the recipe to save is typed." });
    name.setAttribute("aria-label", name.placeholder);
    name.autocomplete = "off";
    name.spellcheck = false;
    name.maxLength = 80;
    const ok = el("button", "", t({ id: "recipe.saved.save", defaultMessage: "Save", description: "Button beside the field for a recipe's name: it saves the steps on show as a recipe with that name." }));
    ok.type = "submit";
    const said = el("span", "said");
    said.setAttribute("role", "alert");
    form.append(name, ok, said);
    const undo = el("button", "chip back");
    undo.type = "button";
    $("saved").append(el("span", "caption", t({ id: "recipe.saved.caption", defaultMessage: "Recipes", description: "Caption before the row of saved recipes, under the palette." })), list, offer, form, undo);
    parts = { list, offer, form, undo };

    const word = () => {
      const given = name.value.trim().toLowerCase();
      const there = saved.find((r) => r.name.toLowerCase() === given);
      ok.textContent = there
        ? t({ id: "recipe.saved.replace", defaultMessage: "Replace", description: "Button that takes the place of Save when the name typed is that of a saved recipe: that recipe gets the steps on show." })
        : t({ id: "recipe.saved.save", defaultMessage: "Save", description: "Button beside the field for a recipe's name: it saves the steps on show as a recipe with that name." });
      ok.title = there ? t({ id: "recipe.saved.replace.tip", defaultMessage: "“{name}” gets these steps", description: "Tooltip of the Replace button shown when the name typed is that of a saved recipe; {name} is that recipe's name." }, { name: there.name }) : "";
      said.textContent = "";
    };
    const close = () => {
      naming = false;
      shelf();
    };
    offer.addEventListener("click", () => {
      naming = true;
      name.value = origin;
      word();
      shelf();
      name.focus();
      name.select();
    });
    name.addEventListener("input", word);
    name.addEventListener("keydown", (e) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      close();
      offer.focus();
    });
    // A click on the button leaves the cursor in the field, so the form stays open for it.
    ok.addEventListener("mousedown", (e) => e.preventDefault());
    form.addEventListener("focusout", () => setTimeout(() => {
      if (naming && document.hasFocus() && !form.contains(document.activeElement)) close();
    }));
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const reply = await store(name.value, ui.chain());
      if (reply.wrong) {
        said.textContent = reply.wrong;
        name.focus();
        return;
      }
      old = last?.revision;
      current = reply.name;
      back = null;
      close();
    });
    undo.addEventListener("click", () => {
      const run = back.run;
      back = null;
      old = last?.revision;
      run();
      shelf();
    });
  }

  /** Makes a step another kind of the same thing. What both kinds have is kept. */
  function retype(step, kind) {
    if (kind.type === step.type) return;
    const keep = new Set([...(specs[kind.type]?.fields || []), ...COMMON].map((f) => f.name));
    step.values = { ...(kind.preset || {}), ...Object.fromEntries(Object.entries(step.values).filter(([name]) => keep.has(name))) };
    step.type = kind.type;
    nodeOf(step).replaceWith(renderStep(step));
    active = step.key;
    refresh(step);
    number();
    focusFirst(step);
    ui.edited();
  }

  // One step is open at a time. A step opens when the keyboard or the
  // pointer enters it. Opening one closes another and moves what is below,
  // so with the pointer it waits until the button is let go: the click
  // lands where it was aimed.
  let pressed = false, wanted = null;

  function activate(key) {
    wanted = null;
    if (active === key) return;
    active = key;
    number();
  }

  function wantActive(key) {
    if (pressed) wanted = key; else activate(key);
  }

  function settle() {
    pressed = false;
    if (wanted != null) activate(wanted);
  }

  // ------------------------------------------------------- the editor's part --

  /** Takes the chain: the JSON of a config file. */
  function show(chain) {
    filter.values = { ...(chain.select || {}), ...(chain.group_by_stem ? { group_by_stem: true } : {}) };
    filter.shown = Object.keys(filter.values).length > 0;
    steps = (chain.actions || []).map(({ type, enabled, ...values }) => ({ key: ++keys, type, on: enabled !== false, values }));
    active = null;
    restored = true;
    pinned = pinnedAt = null;
    $("steps").replaceChildren();
    renderSteps();
  }

  /** Gives the chain as the controls have it. */
  function chain() {
    const { group_by_stem: group, ...select } = filter.values;
    const out = { version: 1 };
    if (Object.keys(select).length) out.select = select;
    if (group) out.group_by_stem = true;
    out.actions = steps.map((step) => ({ type: step.type, ...step.values, ...(step.on ? {} : { enabled: false }) }));
    return out;
  }

  const empty = () => !steps.length && !Object.keys(filter.values).length;

  /** Shows the engine's answer on the steps: what each changed, what it lacks, what is wrong. */
  function mark(preview) {
    last = preview;
    $("pick").hidden = !(steps.some((s) => s.on) && preview.total > 0 && !preview.selected);
    // An answer about other steps than these says nothing here: the next one will.
    const stale = preview.steps.length !== steps.length || preview.steps.some((s, i) => s.type !== steps[i].type);
    if (!stale && preview.revision !== old) {
      old = null;
      current = preview.recipe || "";
    }
    shelf();
    if (pinned != null && !steps.some((step) => step.key === pinned)) unpin();
    if (stale) return;
    if (pinned != null && preview.revision !== pinnedAt) showPinned();
    suggest(preview.suggestions || []);
    if (restored) {
      // A step that waits for a value is kept switched off by the engine. Here it is on.
      restored = false;
      steps.forEach((step, i) => {
        if (!preview.steps[i].waiting || step.on) return;
        step.on = true;
        nodeOf(step).querySelector(".on").checked = true;
        refresh(step);
      });
    }
    const stuck = preview.problems.some((p) => p.severity === "error"); // nothing runs until it is fixed
    const errors = preview.problems.filter((p) => p.severity === "error" && p.path?.startsWith("/actions/"));
    $("steps").querySelectorAll(".needs").forEach((n) => n.classList.remove("needs"));
    steps.forEach((step, i) => {
      const li = nodeOf(step), info = preview.steps[i];
      const mine = errors.filter((p) => p.path.split("/")[2] === String(i));
      let text = "", kind = "", title = "";
      if (mine.length) {
        text = `⚠︎ ${mine[0].message}`;
        kind = "bad";
        title = mine.map((p) => p.message).join(". ");
        for (const p of mine) {
          const node = li.querySelector(`[data-name="${p.path.split("/")[3]}"]`);
          if (!node) continue;
          if (!node.classList.contains("invalid")) node.dataset.title = node.title; // as /panels.js marks a control
          node.classList.add("invalid");
          node.title = p.message;
        }
      } else if (!step.on) {
        text = t({ id: "recipe.step.result.off", defaultMessage: "off", description: "Shown at the end of a step's line when the step is switched off." });
      } else if (info.waiting) {
        text = t({ id: "recipe.step.result.waiting", defaultMessage: "not used yet", description: "Shown at the end of a step's line when the step still lacks a value and so does nothing." });
        title = t({ id: "recipe.step.result.waiting.tip", defaultMessage: "{why}. Fill it in and the step runs.", description: "Tooltip of “not used yet” at the end of a step's line; {why} is a sentence, without full stop, about the missing value." }, { why: info.why });
        li.querySelector(`[data-name="${info.waiting}"]`)?.classList.add("needs");
      } else if (stuck) {
        title = t({ id: "recipe.step.result.stuck.tip", defaultMessage: "Nothing runs until the step marked in red is put right", description: "Tooltip at the end of a step's line when another step has an error, so that no step shows what it changes." });
      } else if (!preview.selected) {
        title = t({ id: "recipe.step.result.unselected.tip", defaultMessage: "Select items to see what this step changes", description: "Tooltip at the end of a step's line when no item is selected, so that the step has nothing to show." });
      } else if (step.type === "set_tag") {
        // It changes no name: what it counts is the files it writes into.
        text = info.changes
          ? t({ id: "recipe.step.result.updated", defaultMessage: "{n} updated", description: "Shown at the end of the line of a step that writes into files, as the Tags step does; {n} is the number of files it writes into." }, { n: info.changes })
          : t({ id: "recipe.step.result.unchanged", defaultMessage: "no change", description: "Shown at the end of a step's line when the step changes no name." });
        kind = info.changes ? "hit" : "";
        title = info.changes
          ? plural(
            info.changes,
            { id: "recipe.step.result.updated.tip.one", defaultMessage: "This step writes into {n} file", description: "Singular of the tooltip of the count at the end of the line of a step that writes into files, as the Tags step does; {n} is the number of files, here 1." },
            { id: "recipe.step.result.updated.tip.many", defaultMessage: "This step writes into {n} files", description: "Plural of the tooltip of the count at the end of the line of a step that writes into files, as the Tags step does; {n} is the number of files." },
          )
          : t({ id: "recipe.step.result.unwritten.tip", defaultMessage: "This step writes nothing: the selected files hold this text in the tag already", description: "Tooltip of “no change” at the end of the line of the Tags step, when it has nothing to write into the selected files." });
      } else {
        text = info.changes
          ? t({ id: "recipe.step.result.changed", defaultMessage: "{n} changed", description: "Shown at the end of a step's line; {n} is the number of names that the step changes." }, { n: info.changes })
          : t({ id: "recipe.step.result.unchanged", defaultMessage: "no change", description: "Shown at the end of a step's line when the step changes no name." });
        kind = info.changes ? "hit" : "";
        title = info.changes
          ? plural(
            info.changes,
            { id: "recipe.step.result.changed.tip.one", defaultMessage: "This step changes {n} name", description: "Singular of the tooltip of the count at the end of a step's line; {n} is the number of names the step changes." },
            { id: "recipe.step.result.changed.tip.many", defaultMessage: "This step changes {n} names", description: "Plural of the tooltip of the count at the end of a step's line; {n} is the number of names the step changes." },
          )
          : t({ id: "recipe.step.result.unchanged.tip", defaultMessage: "This step leaves every selected name as it is", description: "Tooltip of “no change” at the end of a step's line." });
      }
      const result = li.querySelector(".result");
      result.textContent = text;
      result.className = `result ${kind}`.trim();
      const look = step.key === pinned ? t({ id: "recipe.step.result.pinned.tip", defaultMessage: "The list shows the names as they are after this step. Click to show the final names.", description: "Last part of the tooltip at the end of a step's line, while the list is kept on the names after that step." })
        : t({ id: "recipe.step.result.look.tip", defaultMessage: "Point here to see the names as they are after this step; click to keep them on show.", description: "Last part of the tooltip at the end of a step's line: pointing shows the names after that step, a click keeps them." });
      result.title = `${title && !/[.!?]$/.test(title) ? `${title}.` : title} ${look}`.trim();
    });
    const listed = nodeOf(filter)?.querySelector(".result");
    if (listed) {
      listed.textContent = plural(
        preview.total,
        { id: "recipe.filter.listed.one", defaultMessage: "{n} item listed", description: "Singular of the count at the end of the Filter line; {n} is the number of items the filter lists." },
        { id: "recipe.filter.listed.many", defaultMessage: "{n} items listed", description: "Plural of the count at the end of the Filter line; {n} is the number of items the filter lists." },
      );
    }
  }

  // ---------------------------------------------------------------- palette --

  function chips() {
    const bar = $("chips");
    for (const group of GROUPS) {
      const chip = el("button", "chip", group.title);
      chip.type = "button";
      chip.dataset.group = group.id;
      const names = group.kinds.map((k) => k.name).filter(Boolean);
      chip.title = names.length ? t({ id: "recipe.palette.group.tip", defaultMessage: "Add a step. {group}: {kinds}", description: "Tooltip of a palette button; {group} is the group's name, {kinds} its kinds in lower case, as in “Replace: a text, a pattern”." }, { group: group.title, kinds: names.join(", ").toLowerCase() })
        : t({ id: "recipe.palette.action.tip", defaultMessage: "Add a step: {what}", description: "Tooltip of a palette button whose group is one action; {what} says what it does, in lower case, as in “change the extension”." }, { what: specs[group.kinds[0].type]?.help.toLowerCase() });
      chip.addEventListener("click", () => add(group.kinds[0]));
      glimpses(chip, () => ({ lead: t({ id: "recipe.footer.lead.step", defaultMessage: "With this step", description: "Start of the footer text shown while pointing at a palette button or a suggested step, as in “With this step: 3 names would change”." }), chain: plus({ type: group.kinds[0].type, ...(group.kinds[0].preset || {}) }) }));
      bar.append(chip);
    }
    const which = el("button", "chip apart", t({ id: "recipe.palette.filter", defaultMessage: "Filter", description: "Palette button, apart from the actions, that shows or hides the Filter line, which chooses the items the list shows (a noun)." }));
    which.type = "button";
    which.id = "filter";
    which.title = t({ id: "recipe.palette.filter.tip", defaultMessage: "Choose which items are listed: by name, files or folders, subfolders", description: "Tooltip of the palette button Filter." });
    which.addEventListener("click", () => {
      if (filter.shown) { remove(filter); return; }
      filter.shown = true;
      active = filter.key;
      renderSteps();
      if (last) mark(last);
      focusFirst(filter);
    });
    bar.append(which);
  }

  /** Every action by name: type a word, or just look down the list. */
  function finder() {
    const box = $("find"), list = $("found");
    box.placeholder = `${t({ id: "recipe.finder.hint", defaultMessage: "Find an action…", description: "Placeholder of the palette's search field, which lists the actions that match the words typed." })}  ${MAC ? "⌘K" : "Ctrl+K"}`;
    const all = GROUPS.flatMap((group) => group.kinds.map((kind) => {
      const help = specs[kind.type]?.help || "";
      return { group, kind, help, text: `${group.title} ${kind.name} ${kind.words.replace(/\{\w+\}/g, " ")} ${help} ${words(kind.type)}`.toLowerCase() };
    }));
    let hits = [], at = 0;
    const render = () => {
      const terms = box.value.toLowerCase().split(/\s+/).filter(Boolean);
      hits = all.filter((a) => terms.every((term) => a.text.includes(term)));
      at = Math.max(0, Math.min(at, hits.length - 1));
      list.replaceChildren();
      let group;
      hits.forEach((hit, i) => {
        if (hit.group !== group) list.append(el("div", "group", (group = hit.group).title));
        const row = el("div", i === at ? "hit at" : "hit");
        row.setAttribute("role", "option");
        row.dataset.i = i;
        row.append(el("b", "", hit.kind.name || hit.group.title), el("span", "", capital(hit.help)));
        list.append(row);
      });
      if (!hits.length) list.append(el("div", "none", t({ id: "recipe.finder.none", defaultMessage: "No action matches. Try another word.", description: "Shown in the list under the palette's search field when no action matches the words typed." })));
      list.hidden = false;
      list.querySelector(".at")?.scrollIntoView({ block: "nearest" });
    };
    const choose = (hit) => {
      box.value = "";
      list.hidden = true;
      add(hit.kind);
    };
    box.addEventListener("focus", () => { at = 0; render(); });
    box.addEventListener("input", () => { at = 0; render(); });
    box.addEventListener("blur", () => { list.hidden = true; });
    box.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        at += e.key === "ArrowDown" ? 1 : -1;
        render();
      } else if (e.key === "Enter" && hits[at]) {
        e.preventDefault();
        choose(hits[at]);
      } else if (e.key === "Escape") {
        e.preventDefault();
        box.value = "";
        box.blur();
      }
    });
    // mousedown, and not click, so the field keeps the focus until an action is chosen.
    list.addEventListener("mousedown", (e) => {
      e.preventDefault();
      const row = e.target.closest(".hit");
      if (row) choose(hits[row.dataset.i]);
    });
    list.addEventListener("mousemove", (e) => {
      const row = e.target.closest(".hit");
      if (!row || Number(row.dataset.i) === at) return;
      at = Number(row.dataset.i);
      list.querySelector(".at")?.classList.remove("at");
      row.classList.add("at");
    });
    document.addEventListener("keydown", (e) => {
      if ((MAC ? e.metaKey : e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        box.focus();
        box.select();
      }
    });
  }

  /** The folder tree is out of the way until asked for; the session keeps the choice. */
  function folders(layout) {
    const button = $("folders");
    const showTree = (on) => {
      document.body.classList.toggle("with-tree", on);
      button.setAttribute("aria-pressed", on);
      if (on) document.querySelector("#tree .sel")?.scrollIntoView({ block: "nearest" });
    };
    showTree(!!layout.recipe_tree);
    button.addEventListener("click", () => {
      const on = !document.body.classList.contains("with-tree");
      showTree(on);
      shell.keep({ recipe_tree: on });
    });
  }

  async function start(given) {
    // A change made here is a new start: the way back to what a recipe replaced is gone.
    ui = { ...given, edited() { back = null; given.edited(); } };
    const [catalogue, kept] = await Promise.all([api("actions"), api("recipes")]);
    saved = kept.recipes || [];
    specs = Object.fromEntries(catalogue.actions.map((action) => [action.type, action]));
    chips();
    finder();
    folders(given.layout);
    shelfStart();
    $("pick-all").addEventListener("click", () => ui.select("all"));
    document.addEventListener("pointerdown", () => { settle(); pressed = true; }, true);
    for (const type of ["pointerup", "pointercancel"]) document.addEventListener(type, () => setTimeout(settle), true);
    document.addEventListener("keydown", () => { pressed = false; }, true);
    document.addEventListener("click", (e) => { still = { x: e.clientX, y: e.clientY }; }, true);
    document.addEventListener("pointermove", (e) => { if (still && (e.clientX !== still.x || e.clientY !== still.y)) still = null; }, true);
  }

  /** The types of the steps that run before the one a field is in: some {tokens} have a value only after a step. */
  function earlier(input) {
    const key = Number(input.closest(".step")?.dataset.key);
    const at = steps.findIndex((step) => step.key === key);
    return steps.slice(0, Math.max(at, 0)).filter((step) => step.on).map((step) => step.type);
  }

  return { start, show, chain, mark, empty, earlier };
})();
