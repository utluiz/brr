Say what the names should become, and a model writes the rules. You still get the last word.

Open it with **Create with AI…**, or **File → Create Rules with AI…** (⌘K, or Ctrl+K on Windows and Linux).

![The dialog: a request, the rules a model wrote from it in plain words, and the names they give](images/ai.png)

## How to use it

1. **Write the request.** `replace IMG with Lisbon and put the date first` is plenty.
2. **Pick a model** and press **Create Rules**.
3. **Read the proposal:** each rule as a sentence, and the old and new names of the selected items.
4. **Use These Rules** takes them; **Discard** forgets them. Not quite right? Change the request and ask again.

Nothing changes until **Use These Rules**. Taking the rules replaces the ones you had and keeps the filters. From there it is a rename like any other, with its [preview and undo](Preview-and-Undo).

**The model never renames anything.** It only proposes rules; brr checks them and shows what they do. A model can still misread a request, so read the names before you take the rules.

**Config file**, under the names, shows the same rules as text, to copy or save.

## The models

| Model | Runs | Needs |
|---|---|---|
| **Apple Intelligence** | On your Mac | macOS 27 with Apple Intelligence on. Nothing to download |
| **Qwen3 1.7B**, **Qwen3 0.6B** | On your computer | A download of 1.1 GB or 414 MB, made when you ask for it. **Delete Model…** removes it again |
| **Claude**, **OpenAI**, **Google AI Studio**, **Groq**, **OpenRouter** | At that service | A key of your own. **Get a Key…** opens the service's page |
| **Another server** | Where you say | Its address and the name of its model |

Small models on your computer are quick and private, and best at short, direct requests. A service handles longer ones.

## What leaves your computer

- **A model on your computer:** nothing.
- **A service:** your request and up to 20 of the names, sent to the service you chose with your key. The dialog says so before the key is saved.
- **Another server:** the same, sent to the address you gave. Its key is kept for that address and goes to no other. If the server refuses the key, nothing is saved.
- **Your key** is kept in the system's password store (Keychain, Credential Manager or the desktop's keyring), never in brr's settings.

While a service that bills its use is chosen, **Charges may apply** shows beside the model.

## From a terminal

```sh
brr suggest "remove the first 4 characters" --in ~/Pictures/Lisbon
```

It prints the rules as a config file and asks models on your computer only: [Command line](Command-Line).
