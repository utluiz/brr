# AI options

Provider facts are from web research in December 2026. Accuracy, time and memory are measured on an Apple Silicon Mac, on the CPU only.

## Test results

### How to read them

A test request is a sentence, a few sample names, and the names they should become. An answer passes only if applying its rules to the sample names gives exactly those names. A score such as 7/8 says how many requests of a group passed.

| Group | Requests | What they ask for | Example |
|---|---|---|---|
| Plain edits | 10 | One literal change | "Remove the DSC_ prefix": `DSC_0012.jpg` → `0012.jpg` |
| Two-step, extension | 8 | Two changes in order, or one that needs some care: the extension, every digit, dots in the name only | "Remove 'Screenshot ' from the beginning and replace spaces with dashes": `Screenshot 2026 01 05.png` → `2026-01-05.png` |
| Patterns | 6 | A change that depends on the shape of the name: it takes a pattern, or a rule made for it | "Delete anything inside square brackets, brackets included": `movie[1080p].mkv` → `movie.mkv` |
| Less common rules | 14 | Rules outside the everyday ones: accents, numbers, dates, length, moving a part | "pad the numbers with zeros so they all have 3 digits": `scan 5.png` → `scan 005.png` |
| Order and patterns | 12 | Changes whose order is not the order of the request's words, and changes that take a pattern | "Put 'IMG_' at the front, in capitals; everything else in the name must be lower case": `Beach Day.JPG` → `IMG_beach day.JPG` |

- **The first three groups are the 24 held-out requests.** Held out means kept apart from the requests the prompt is tuned on, so the tuning does not flatter the score.
- **The fourth group** asks for what the everyday rules cannot do. It is kept apart from the tuning as well.
- **The fifth group** is for the prompt that a service gets ([what a service is told](#what-a-service-is-told)). It was written together with that prompt, so it is not held out from it.
- **The prompt is tuned on 30 other requests**: 10 like the first three groups, and 20 for the less common rules.
- Every figure is one run, with the answer held to the schema; the Qwen models run on llama.cpp build b13368. A difference of one or two requests is noise.

### Results

Each model through the app's own path: `ai.Suggest` writes the prompt for the request ([what the model is told](#what-the-model-is-told)), the engine validates the answer, and a refused answer goes back once.

| Model | Download | Plain edits | Two-step, extension | Patterns | All 24 held-out | Less common rules | Time per request | Peak memory |
|---|---|---|---|---|---|---|---|---|
| Qwen3 0.6B | 0.4 GB | 9/10 | 7/8 | 0/6 | **16/24** | **5/14** | 2.1 s | 1.0 GB |
| Qwen3 1.7B, the default | 1.1 GB | 10/10 | 7/8 | 3/6 | **20/24** | **11/14** | 4.4 s | 1.8 GB |
| Qwen3 4B, not offered | 2.5 GB | 10/10 | 7/8 | 4/6 | **21/24** | **12/14** | 11 s | 3.4 GB |
| Apple Intelligence | none | 9/10 | 5/8 | 2/6 | **16/24** | **5/14** | 3.1 s | the system's |

- **Qwen3 1.7B is the default**: four in five requests right, in a few seconds.
- **A larger model buys little.** Qwen3 4B gets one more request right in each set, for 2.3 times the download, twice the memory and 2.5 times the wait.
- **Patterns are the weak spot of every model**, the 4B included.
- **Apple's model needs no download and scores like the small Qwen.** The prompt is tuned for Qwen, and its examples reach Apple's model as part of the instructions.
- **A wrong answer is the normal failure**; an answer the engine cannot read is rare.
- **Memory is used only while a request runs**: the helper exits after each one. The model also loads on every request, which is part of the wait.

Rerun: `BRR_AI_EVAL=<ai folder> BRR_AI_EVAL_MODEL=qwen3-0.6b go test ./ai -run TestAccuracy -v -timeout 30m`. The folder holds the helper and the models as the app keeps them. Without a model the test asks `qwen3-1.7b`; `apple` asks the built-in model and needs no file; `<file>.gguf` asks a model file in `models/` that is not on offer. `BRR_AI_EVAL_SET` picks the requests (`test` for the 24, `fresh` for the 14, `dev` and `more` for the tuning ones) and `BRR_AI_EVAL_ONLY=<id>` one of them.

**The download has its own test:** `BRR_AI_DOWNLOAD=<empty folder> go test ./gui -run TestRealDownload -v` fetches the helper and Qwen3 0.6B through the session, as a click on Download does, then asks the model for a prefix. 414 MB arrive, pass their checksums and are unpacked in 15 s; the answer is right, in 4.2 s on the CPU. The test is skipped unless the variable is set.

### What the model is told

The engine has 33 actions and the menu offers 27 of them. The same 38 requests (the 24 and the 14) with four prompts:

| What the prompt holds | Tokens | Qwen3 0.6B | Qwen3 1.7B | Qwen3 4B | Apple Intelligence |
|---|---|---|---|---|---|
| **The app's: 17 everyday actions and six examples, plus the actions, options and examples that the words of the request ask for** | 1,000 to 1,300 | **21 of 38 · 2.1 s** | **31 of 38 · 4.4 s** | **33 of 38 · 11 s** | **21 of 38 · 3.1 s** |
| Only the everyday part | 1,000 | 15 of 38 | 21 of 38 | not measured | 14 of 38 |
| The whole menu for every request, six examples | 1,700 | 17 of 38 · 4 s | 23 of 38 · 7 s | 31 of 38 · 18 s | 16 of 38 · 6 s |
| The whole menu and all 31 examples | 3,000 | 21 of 38 · 8 s | 30 of 38 · 15 s | 33 of 38 · 32 s | not measured |

- **No prompt beats the app's, and it is the fastest.**
- **The worked examples carry a small model, not the menu.** The whole menu with six examples makes the three smaller models worse and slower. With every example added, the Qwen models are back where the app's prompt puts them, for three to four times the wait.
- **A 4B model can take the whole menu and gains nothing from it.**
- **So the menu has two parts.** Every request gets the everyday part, the same to the letter (a test holds its checksum, since small changes of wording move the results). Ten more actions and nine more options come in when the request says a word for them, each with a worked example: `transliterate`, `renumber`, `reformat_date`, `template` with its tokens, `truncate`, `move_part`, `add_folder_name`, `sanitize`, `decode`, `random`; and "keep only", "leading", "the last dash", "only the first", joined words, repeated words, steps. A request to replace the whole name brings `template` as well, counter or not: nothing else on the menu gives a file a new name. See [prompt.go](../../ai/prompt.go).
- **A small model copies the nearest example almost word for word**, values included. Where a value matters there are two examples with different values, and an option that the request asks about must be given in the answer.
- **Limits.** The words are English: a request in another language gets the everyday part only. Reordering three parts and other pattern work fail. Apple's model copies values from examples (a dash where an underscore is asked for).
- **How far to trust the numbers.** The 14 less common requests are by the author of the word lists, written before the lists. The failures of the 24 held-out requests showed which actions the menu lacked, though the prompt is not tuned on them. The 20 tuning requests for the less common rules (18, 13 and 12 of 20 on the 1.7B, the 0.6B and Apple's model) are in [testdata](../../ai/testdata/cases.json).
- **Not measured: a model trained for the task.** A small model fine-tuned on requests generated from the engine's own registry would need no menu in its prompt.

Rerun the other prompts with the command [above](#results) and `BRR_AI_EVAL_WHOLE=menu` (the whole menu) or `BRR_AI_EVAL_WHOLE=examples` (and every example).

### What a service is told

The model of a service gets the full prompt instead: about 4,400 tokens, the same for every request up to its last turn. A server of the user's own keeps the short one: its model is as likely a small one, and such a server cuts off a prompt longer than the few thousand tokens it is set up for.

- **Why.** A large model reads a long prompt well and guesses where a short one tells it too little. With the short prompt it writes a pattern into an attribute that takes exact text (`replace` with `.*`), lists the actions in the order of the request's words, and has no action for "replace the whole name" when the request also says "counter".
- **What it adds:**
  - the whole menu of 27 actions, with every option;
  - `only_if` and `within` for any action;
  - why the order of the actions decides the result, and which actions come first;
  - which attributes are exact text and which are patterns, and how a pattern is written;
  - 24 common patterns, each checked against the engine by a test;
  - all 39 worked examples, the six on order and patterns last;
  - one line on order after the request.

| Model | Prompt | All 24 held-out | Less common rules | Order and patterns | Time per request |
|---|---|---|---|---|---|
| OpenAI `gpt-6-luna` | Short | not measured | not measured | 8 of the 11 answered | 1.8 s |
| OpenAI `gpt-6-luna` | Full | not measured | not measured | not measured | not measured |
| Claude Haiku, as a stand-in | Short | 24/24 | 14/14 | 11/12 | not measured |
| Claude Haiku, as a stand-in | Full | 24/24 | 14/14 | 12/12 | not measured |
| Qwen3 0.6B | Short | 16/24 | 5/14 | 0/12 | 2.7 s |

- **`gpt-6-luna` misses three patterns with the short prompt:** a prefix for some of the names only, `.*?` where `.*` is needed, and a change inside brackets only. The run ended at the rate limit of the key, before the full prompt was asked.
- **The stand-in shows that the full prompt costs nothing on the plain requests**, not what it gains on a smaller model. Claude Haiku read each prompt as text, without a schema, and may think first. Its one miss with the short prompt needs `within`.
- **A small model does not do these requests:** Qwen3 0.6B lists the actions in the order of the words.
- **The full prompt takes about five times the input tokens of the short one** (about 900, before the schema), which matters for a key with a low limit.
- **How far to trust the numbers.** The list of common patterns covers shapes that the six held-out "Patterns" requests ask for, so their score with the full prompt is not an independent measure.
- **Unverified:** whether each service takes the strict schema of the whole menu. One that refuses it is asked again for plain JSON.

Rerun with a service: `BRR_AI_EVAL_MODEL=openai OPENAI_API_KEY=… BRR_AI_EVAL_SET=order go test ./ai -run TestAccuracy -v`. `openai:<model>` asks another of its models, `BRR_AI_EVAL_PROMPT=short` asks with the short prompt, and `BRR_AI_EVAL_EVERY=7s` waits between requests for a key that takes few a minute.

### Answers tried on the names

A first answer without errors is tried on the sample names. An action that looks for a text or a pattern and changes none of them goes back to the model once, named, with the two usual reasons: a pattern where exact text is read, or an earlier action that took the text away.

- **Sent back:** `replace`, `remove`, `remove_prefix`, `remove_suffix`, `regex`, `crop`, `rearrange`, `move_part`, `reformat_date`, and any action with `only_if` or `within`.
- **Not sent back,** unless it has `only_if` or `within`: an action that tidies (`case`, `clean`, `sanitize`, `strip`) or adds. Nor is one that fails on a bare name because it reads a date or a tag of the file.
- **Kept:** the second answer, unless it has errors, has more actions that find nothing, or cannot be had. Then the first one is the result.
- **Cost:** one more request, only for an answer with such an action. A model is asked twice at most.

| Model | Tried | All 24 held-out | Less common rules | Order and patterns | Sent back | Time per request |
|---|---|---|---|---|---|---|
| Qwen3 0.6B | No | 16/24 | 5/14 | 0/12 | none | 2.2 s |
| Qwen3 0.6B | Yes | 16/24 | 5/14 | 0/12 | 8 of 50 | 2.3 s to 3.2 s by set |
| Claude Haiku, as a stand-in | Yes | not measured | not measured | not measured | 4 of 4, all answered right | not measured |

- **A small model does not use it:** Qwen3 0.6B gives the same answer again each time, at about twice the time for that request.
- **A capable model does.** The stand-in got four first answers with such an action. It corrected three: the pattern in `replace` became a `template`, a `regex` that rewrote brackets as they were became `case` with `within`, and `remove_prefix` moved before `add_prefix`. It repeated the fourth, a `remove` of a text that the sample names do not hold, which is the right answer there.
- **Not measured:** `gpt-6-luna`, and any model over a whole set of requests where the check matters.

`BRR_AI_EVAL_TRY=off` runs the accuracy test without it.

### Thinking

Qwen3 can think before it answers. The 24 held-out requests with thinking off and on, measured with a shorter prompt than the app's ([spikes/ai-accuracy](../../spikes/ai-accuracy/)), so these scores do not compare with the tables above:

| Model | Thinking off | Thinking on |
|---|---|---|
| Qwen3 0.6B | 14/24 · 1.4 s | 10/24 · 5.7 s |
| Qwen3 1.7B | 17/24 · 2.5 s | 18/24 · 17 s |

Thinking does not pay: worse on the small model, one more request right on the larger one for seven times the wait. The app runs the models with thinking off.

Rerun: `python3 spikes/ai-accuracy/run.py --bin <llama folder> --model <file.gguf>`.

## What to do about patterns

1. **Purpose-built actions come before `regex`**, so common requests need no pattern: `strip` removes a kind of character, `clean` the text in brackets, `crop` what is before or after a marker. Requests that do need a pattern stay weak ([results](#results)).
2. **Apple's built-in model**, with no download, is no better at them (2/6).
3. **A larger local model** helps a little (4/6 with Qwen3 4B), at 2.5 times the wait.
4. **A service on the internet** is for the rest, with a prompt of its own: [what a service is told](#what-a-service-is-told).
5. **The [pattern editor](../architecture.md#pattern-editor) asks for one pattern, not for rules** ([pattern.go](../../ai/pattern.go)), of any model the user has set up:
   - **The request:** instructions of about 1,200 tokens, the same for every request, then what the user typed, what the rule does with the pattern (replace, pick the files, edit inside, split), the part of the name it is tried on, and up to 20 sample names. The instructions say which dialect the engine reads and list the common patterns of the full prompt.
   - **The answer:** `{"pattern", "explanation"}`, held to a schema; the explanation is one or two sentences in the language of the request.
   - **The engine reads the pattern and tries it on the sample names.** One that cannot be read, or that finds nothing, goes back to the model once. A pattern written as `/…/i` is taken without its slashes, with `(?i)` for the flag.
   - **Not measured** against any model.

## Providers

| Provider | Footprint | Available on | Reached through |
|---|---|---|---|
| Apple built-in model | No download | macOS 26+, Apple Silicon, Apple Intelligence switched on | The `fm` command of macOS 27, once its terms are accepted (`sudo fm license`). It reads Apple's own kind of schema, not plain JSON Schema. macOS 26 has no such command: it would need a small Swift helper, which the app does not have. Limit of 4,096 tokens per session |
| Windows built-in model (Phi Silica) | No download | Copilot+ PCs; elsewhere only a preview path needing a recent GPU. Replacement announced for January 2027 | [Windows AI APIs](https://learn.microsoft.com/en-us/windows/ai/apis/phi-silica) |
| llama.cpp | 18 MB download (60 MB unpacked) + model file | [Prebuilt](https://github.com/ggml-org/llama.cpp/releases) for macOS arm64, Windows and Linux on x64 and ARM; none for Intel Macs. The Linux one needs the system's OpenMP library (`libgomp1`) | Its one-shot tool, held to the app's JSON schema, run once per request. Its server offers a local OpenAI-compatible API that [enforces a JSON schema](https://github.com/ggml-org/llama.cpp/tree/master/tools/server) |
| OpenAI, Google AI Studio, Groq, OpenRouter, another server | None | A key of the user's own; a local server such as Ollama or LM Studio needs none | One client for the chat-completions API they share: [services](#services-on-the-internet) |
| Claude | None | A key of the user's own | Anthropic's Go client and Messages API, which holds the answer to the schema. Its OpenAI-compatible layer is not used |

## Services on the internet

The picker lists them under "With a key of your own". A service gets the request and up to 20 sample names, and only once the user has saved a key for it (D22). The facts are from each service's documentation.

| Service | Model asked first | Without paying | What is sent is | Key from |
|---|---|---|---|---|
| Claude | `claude-opus-5-6` | No | Kept for 30 days, which this model requires | [platform.claude.com](https://platform.claude.com/settings/keys) |
| OpenAI | `gpt-6-luna` | No | Not used for training; kept up to 30 days against abuse | [platform.openai.com](https://platform.openai.com/api-keys) |
| Google AI Studio | `gemini-3.5-flash-lite` | Yes; the limits are shown in AI Studio | **Free tier: used to improve Google's products, and people may read it.** Paid tier: not used | [aistudio.google.com](https://aistudio.google.com/apikey) |
| Groq | `openai/gpt-oss-20b` | Yes: 10 requests a minute, 100 a day | Not kept by default | [console.groq.com](https://console.groq.com/keys) |
| OpenRouter | `openrouter/free` | Yes: 20 requests a minute, 50 a day | **Up to the host of the model: a free one may keep it and train on it** | [openrouter.ai](https://openrouter.ai/keys) |
| Another server | Named by the user | — | A server the user names: Ollama, LM Studio, or any service with the same API | — |

- **One client serves five of them** ([remote.go](../../ai/remote.go)): they share OpenAI's chat-completions API. Claude has an API of its own and goes through Anthropic's Go client ([claude.go](../../ai/claude/claude.go)).
- **The differences are handled as they show.** A request starts with what the service is known to take: the field that bounds the answer, the setting that keeps thinking short, a strict JSON schema. A request refused for one of these is sent again without it (schema, then plain JSON, then the examples alone), and what worked is remembered for the model.
- **A strict schema wants every attribute given**, so an optional one may be `null`, and the nulls are taken out before the engine reads the answer. It has no `const`, which Google's schema subset lacks, and no bounds on the list.
- **A failure is one of nine reasons** (key refused, limit reached, no credit, no such model, answer cut short, declined, unreachable, answer unusable, other), worded by the app, with the service's own message after it. Package `ai` gives the reason, never words of its own for the window. For no credit, no such model and a limit without a time to wait, the error names the model asked and says to try another: a key works with some of a service's models and not with others, and the service does not say which. Google answers a wrong key with status 400 and wraps the error in a list; OpenRouter can report an error under status 200.
- **Claude** is asked at low effort, with thinking left to the model. An answer that broke the schema is asked for once more. Server-side fallbacks are on: a request that the model declines may be answered by another Claude model.
- **At most ten models of a service are offered** ([models.go](../../ai/models.go)), out of lists that run to hundreds. A list gives little to go by, so it is a guess from names and dates. Left out: a model whose name says it speaks, listens, draws, searches, judges or embeds; a dated copy of a model that is also listed; one with a day set to be switched off, or marked inactive or retired; and, where the list says so, one that gives more than text or cannot be held to a schema. First come the service's own model and the one chosen, then the ones without cost, the family of the service's own model, and the newest. Any other model can still be typed by name. A server of the user's own lists all it holds.

  | List of | Says about a model | As of December 2026 |
  |---|---|---|
  | OpenAI | Name, date, day to be switched off | 95 listed, 19 suit, 10 offered |
  | OpenRouter | The same, and what it gives, which request fields it takes, its price | 491 listed, 407 suit, `openrouter/free` and nine free ones offered |
  | Claude | Name, date, whether it is active, deprecated or retired | From the client's documentation |
  | Groq, Google AI Studio | Name; Groq also a date and whether it is active | From documentation |

- **Keys are kept by the system** (Keychain, Credential Manager) through [go-keyring](https://github.com/zalando/go-keyring), never in the settings, and never sent back to a page. A key is checked first, by asking the service for its list of models, which costs nothing. The key of a server of the user's own is kept for its address, path included, and is sent to no other. Such a server is saved with its key or not at all: a key that it refuses leaves the server that was saved before. On macOS other programs of the same user may be able to read a saved key.
- **A key in the environment serves where none is saved:** `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `GROQ_API_KEY`, `OPENROUTER_API_KEY`. A service that is ready this way is still not offered first.
- **Requests go over HTTPS**, or over HTTP to this computer for a local server, and are not sent on to another address.
- **Not in the command line.** `brr suggest` asks models on this computer only: the network client would take `brr` from 5.9 MB to about 9 MB.
- **Verified against the live service: OpenAI** (as of December 2026). With a real key, `gpt-6-luna` is in its list of models and takes the request as it is first written: the strict schema as `json_schema`, `max_completion_tokens` and `reasoning_effort: none`. It answers with rules the engine accepts, in one attempt and about two seconds. The test that asks is skipped unless a service is named: `BRR_AI_LIVE=openai OPENAI_API_KEY=… go test ./ai -run LiveService -v` ([live_test.go](../../ai/live_test.go)); it takes any of the five services by id, with the key in that service's variable. `go test ./gui -run LiveService` does the same through the window's own path: Save Key, then Create Rules ([assist_live_test.go](../../gui/assist_live_test.go)). Both pass with OpenAI.
- **Unverified: the other services, and Claude.** No request has been made to them with a real key; the tests answer in each service's documented form. From documentation alone, or inferred: the form of Google's and Groq's model lists and of Google's errors on the OpenAI-compatible endpoint; the messages of Groq and OpenRouter for a schema that a model cannot keep; `json_schema` on Ollama's `/v1`; Anthropic's terms on training; the address of Claude's key page.
- **Accuracy:** [what a service is told](#what-a-service-is-told). Measured for OpenAI only, and with the short prompt only.
- **Open:** asking OpenRouter only for hosts that keep nothing (`data_collection: deny`), which rules out most free models.

## Charges

Both AI dialogs show "Charges may apply", after a warning sign, beside the model while the chosen model is a service that bills its use. A model on this computer shows nothing, and neither does a server at `localhost`. Under the pointer, or after a click, the notice says three things: that the service is likely to consume credits of the user's account; what a request is made of; and an estimate.

| One request for | The app's own part | Sent in all | Received |
|---|---|---|---|
| Rules, full prompt | about 8,400 tokens: 4,400 of text and 4,000 for the schema of the answer | about 8,600 | about 120 |
| Rules, short prompt | about 3,100: 1,100 of text and 2,000 for the schema | about 3,300 | about 120 |
| A pattern | about 1,300 | about 1,500 | about 30 |

- **The numbers are estimates** (`RulesUsage` and `PatternUsage` in [pattern.go](../../ai/pattern.go)), made from the prompt that the app sends: four characters to a token for text, three for the schema, a request of one sentence with 20 names, and an answer of three rules. Each service counts tokens in its own way.
- **Not in them:** what a model spends on reasoning before it answers, and the second request when an answer is sent back, which about doubles the total.
- **Which prompt a service gets:** [what a service is told](#what-a-service-is-told).

## Models

- **Qwen3 0.6B**: the "small" option, for plain edits.
- **Qwen3 1.7B**: the smallest tested model that also handles two-step requests.
- **Qwen3 4B** (2.5 GB): measured and not offered. One more request right in each set does not pay for the size and the wait.
- All three are Apache-2.0 and llama.cpp is MIT, so they fit the [no-GPL rule](tooling.md#licences).
- The publisher's own files are 8-bit only (0.64 GB and 1.8 GB). The 4-bit files used here are Unsloth's conversions on Hugging Face, pinned to a commit and a SHA-256 in [sources.go](../../ai/sources.go), which matters for decision D23.
- llama.cpp's Windows zips carry no copy of its own MIT licence: add one if they are mirrored (D23).
- Gemma 3 270M (0.25 GB) is not tested; in one published test it fails a JSON task that Qwen3 0.6B passes.

## Findings for the build

- **Pin a llama.cpp build number.** Its versioned releases carry no binaries; those sit on numbered builds.
- **Set memory options explicitly.** The defaults take 1.3 GB for the 0.4 GB model; a 2,048-token context, batch 512 and no weight repacking take 0.73 GB at the same speed.
- **The batch must hold the whole prompt.** Build b13368's one-shot tool answers nothing when a prompt of more than 1,024 tokens meets a smaller batch. The app runs it with a 4,096-token context and batch.
- **The GPU can fail to start** (inside a sandbox, for one): the app then retries on the CPU and remembers.
- **`fm models` ends with an error when Apple's cloud model is missing** (no iCloud account), though the model on the Mac is fine: read the `system` line, not the exit code.
- **Unverified:** macOS signing rules for a downloaded helper; GPU speed; the [services on the internet](#services-on-the-internet) other than OpenAI.

## Why not

- **Linking llama.cpp into the app:** adds C code to the build, and the engine could not be downloaded on demand. See D20 in [decisions](../decisions.md).
- **Candle (pure Rust engine):** no built-in schema enforcement, and much slower in the comparisons found.

## Sources

- Models: [small LLMs locally](https://komelin.com/blog/using-small-llms-locally), [AscentCore benchmark](https://ascentcore.com/2026/04/01/small-llm-performance-benchmark/), [lightweight models](https://www.premai.io/blog/best-lightweight-language-models-worth-running/)
- Engines: [llama-cpp-2 vs Candle](https://github.com/rkendel1/rust-ml-runtime/pull/47), [runtime comparison](https://docs.preburner.io/about/comparison/)
- Apple: [Foundation Models framework](https://developer.apple.com/videos/play/wwdc2025/286/), [third-generation models](https://machinelearning.apple.com/research/introducing-third-generation-of-apple-foundation-models)
- Remote APIs: [API compatibility by provider](https://www.developersdigest.tech/reference/api-compatibility), [LM Studio structured output](https://lmstudio.ai/docs/developer/openai-compat/structured-output)
