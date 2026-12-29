#!/usr/bin/env python3
"""Accuracy test: plain-language rename request -> action chain, via llama.cpp.

A chain passes when applying it to the case's sample names gives exactly the expected names.
Usage: python3 run.py --bin DIR_WITH_LLAMA_TOOLS --model PATH/model.gguf [--set dev|test] [--prompt v1|v2]
Transports: "cli" runs llama-completion once per request (no socket needed); "server" uses llama-server.
"""
import argparse, json, os, re, resource, secrets, socket, subprocess, sys, tempfile, time, urllib.request
from pathlib import Path

HERE = Path(__file__).parent

# ---- Output schema: the proposed protocol, minus fields a model rarely needs ----
def variant(type_, required, optional=()):
    fields = {"text": {"type": "string"}, "find": {"type": "string"}, "with": {"type": "string"},
              "pattern": {"type": "string"}, "at": {"type": "integer"}, "count": {"type": "integer", "minimum": 0},
              "from": {"enum": ["start", "end"]}, "ignore_case": {"type": "boolean"},
              "target": {"enum": ["name", "extension", "full"]}}
    props = {"type": {"const": type_}}
    for f in list(required) + list(optional) + ["target"]:
        props[f] = fields[f]
    return {"type": "object", "properties": props, "required": ["type", *required], "additionalProperties": False}

SCHEMA = {"type": "object", "additionalProperties": False, "required": ["actions"], "properties": {"actions": {
    "type": "array", "minItems": 1, "maxItems": 6, "items": {"anyOf": [
        variant("add_prefix", ["text"]), variant("add_suffix", ["text"]), variant("insert", ["text", "at"]),
        variant("replace", ["find", "with"], ["ignore_case"]), variant("remove", ["text"], ["ignore_case"]),
        variant("remove_prefix", ["text"]), variant("remove_suffix", ["text"]),
        variant("remove_chars", ["count", "from"]), variant("regex", ["pattern", "with"], ["ignore_case"])]}}}}

SYSTEM = """You turn a file-renaming request into a list of rename actions, written as JSON.
Actions run in order; each one edits the result of the previous one.
An action edits the file name WITHOUT its extension ("photo" in "photo.jpg"), unless it has "target":"extension" (only the extension, "jpg") or "target":"full" (the whole name).

Action types:
- add_prefix {text}: put text at the start of the name.
- add_suffix {text}: put text at the end of the name, before the extension.
- insert {text, at}: insert text at character position "at" (0 = start).
- replace {find, with}: replace every occurrence of the exact text "find" with "with".
- remove {text}: delete every occurrence of the exact text.
- remove_prefix {text}: delete the text if the name starts with it.
- remove_suffix {text}: delete the text if the name ends with it.
- remove_chars {count, from}: delete "count" characters from the "start" or the "end".
- regex {pattern, with}: regular-expression replace; "with" can use $1, $2 for groups.

Use the fewest and simplest actions that do the job. Use regex only when no other action can."""

SHOTS = [  # few-shot examples (prompt v2); none of them is a dev or test case
    ("Remove 'old_' from the front and put '_done' at the end", ["old_task.txt", "old_list.md"],
     [{"type": "remove_prefix", "text": "old_"}, {"type": "add_suffix", "text": "_done"}]),
    ("Swap the two parts around the plus sign", ["red+blue.png", "up+down.gif"],
     [{"type": "regex", "pattern": "^(.*)\\+(.*)$", "with": "$2+$1"}]),
    ("Use TXT as the extension instead of txt", ["a.txt", "b.txt"],
     [{"type": "replace", "find": "txt", "with": "TXT", "target": "extension"}]),
    ("Drop the first character and delete every '#'", ["x#12#a.csv", "y#7.csv"],
     [{"type": "remove_chars", "count": 1, "from": "start"}, {"type": "remove", "text": "#"}]),
]

def user_msg(request, names):
    return "Request: " + request + "\nExample file names:\n" + "\n".join("- " + n for n in names)

def messages(case, prompt):
    msgs = [{"role": "system", "content": SYSTEM}]
    if prompt == "v2":
        for req, names, actions in SHOTS:
            msgs += [{"role": "user", "content": user_msg(req, names)},
                     {"role": "assistant", "content": json.dumps({"actions": actions}, ensure_ascii=False)}]
    return msgs + [{"role": "user", "content": user_msg(case["request"], case["names"])}]

# ---- Reference interpreter for the actions (stands in for the core, which does not exist yet) ----
def expand(template, m):
    out, i = [], 0
    while i < len(template):
        c, nxt = template[i], template[i + 1] if i + 1 < len(template) else ""
        if c == "$" and nxt == "$":
            out.append("$"); i += 2
        elif c == "$" and nxt == "{" and "}" in template[i:]:
            j = template.index("}", i); key = template[i + 2:j]
            out.append(m.group(int(key) if key.isdigit() else key) or ""); i = j + 1
        elif c in "$\\" and nxt.isdigit():
            out.append(m.group(int(nxt)) or ""); i += 2
        else:
            out.append(c); i += 1
    return "".join(out)

def apply(a, s):
    t, flags = a["type"], re.IGNORECASE if a.get("ignore_case") else 0
    if t == "add_prefix": return a["text"] + s
    if t == "add_suffix": return s + a["text"]
    if t == "insert":
        at = max(0, min(len(s), a["at"] if a["at"] >= 0 else len(s) + a["at"]))
        return s[:at] + a["text"] + s[at:]
    if t == "replace": return re.sub(re.escape(a["find"]), lambda m: a["with"], s, flags=flags) if a["find"] else s
    if t == "remove": return re.sub(re.escape(a["text"]), "", s, flags=flags) if a["text"] else s
    if t == "remove_prefix": return s[len(a["text"]):] if a["text"] and s.startswith(a["text"]) else s
    if t == "remove_suffix": return s[:-len(a["text"])] if a["text"] and s.endswith(a["text"]) else s
    if t == "remove_chars":
        n = a["count"]
        return s[n:] if a["from"] == "start" else (s[:-n] if n else s)
    if t == "regex": return re.sub(a["pattern"], lambda m: expand(a["with"], m), s, flags=flags)
    raise ValueError("unknown action type " + t)

def split(name):
    i = name.rfind(".")
    return (name, None) if i <= 0 else (name[:i], name[i + 1:])

def run_chain(actions, name):
    for a in actions:
        target = a.get("target", "name")
        if target == "full":
            name = apply(a, name); continue
        stem, ext = split(name)
        if target == "name": stem = apply(a, stem)
        elif ext is not None: ext = apply(a, ext)
        name = stem if ext is None else stem + "." + ext
    return name

# ---- Transport 1: one llama-completion process per request ----
def chatml(msgs, reasoning):
    text = "".join(f"<|im_start|>{m['role']}\n{m['content']}<|im_end|>\n" for m in msgs) + "<|im_start|>assistant\n"
    return text if reasoning == "on" else text + "<think>\n\n</think>\n\n"   # what Qwen3's template emits with thinking off

class Cli:
    def __init__(self, args):
        self.args, self.dir = args, tempfile.mkdtemp(prefix="rn-ai-")
        self.schema = os.path.join(self.dir, "schema.json")
        json.dump(SCHEMA, open(self.schema, "w"))
        self.peak, self.load_s = 0, 0.0
    def run(self, prompt_text, grammar, max_tokens):
        prompt = os.path.join(self.dir, "prompt.txt")
        open(prompt, "w", encoding="utf-8").write(prompt_text)
        cmd = [os.path.join(self.args.bin, "llama-completion"), "-m", self.args.model, "-f", prompt,
               *(["-jf", self.schema] if grammar else []), "-no-cnv", "--no-display-prompt", "--simple-io", "--no-warmup",
               "-n", str(max_tokens), "--temp", "0", "--seed", "1",
               "-c", "2048", "-b", "512", "-nr",   # small context, no weight repacking: ~0.7 GB peak instead of 1.3 GB
               *([] if self.args.gpu else ["-dev", "none"])]
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
        self.peak = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss / 2**20   # largest child so far; bytes on macOS
        if (m := re.search(r"load time\s*=\s*([\d.]+) ms", p.stderr)): self.load_s = float(m.group(1)) / 1000
        perf = p.stderr.split("prompt eval time")[-1]
        tps = re.search(r"eval time\s*=.*?([\d.]+) tokens per second", perf)
        ntok = re.search(r"\beval time\s*=\s*[\d.]+ ms /\s*(\d+) (?:runs|tokens)", perf)
        if p.returncode != 0: raise RuntimeError("llama-completion failed: " + p.stderr[-300:])
        return p.stdout, int(ntok.group(1)) if ntok else 0, float(tps.group(1)) if tps else 0.0
    def ask(self, msgs):
        if self.args.reasoning == "off":
            return self.run(chatml(msgs, "off"), True, 400)
        # Thinking on: let the model reason freely first, then force the JSON after its own </think>.
        start = chatml(msgs, "on") + "<think>\n"
        thought, n1, _ = self.run(start, False, 1200)
        thought = thought.split("</think>")[0].replace("[end of text]", "").strip()
        raw, n2, tps = self.run(start + thought + "\n</think>\n\n", True, 400)
        return raw, n1 + n2, tps
    def close(self): pass

# ---- Transport 2: llama-server (the planned design; needs permission to listen on a local port) ----
class Server:
    def __init__(self, args):
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0)); port = s.getsockname()[1]
        self.key, self.base, self.args = secrets.token_hex(16), f"http://127.0.0.1:{port}", args
        cmd = [os.path.join(args.bin, "llama-server"), "-m", args.model, "--host", "127.0.0.1", "--port", str(port),
               "--api-key", self.key, "-c", "2048", "-b", "512", "-nr", "-np", "1", "--no-webui", "--reasoning", args.reasoning,
               *([] if args.gpu else ["-dev", "none"])]
        self.log, t0 = open(HERE / "server.log", "w"), time.time()
        self.proc = subprocess.Popen(cmd, stdout=self.log, stderr=subprocess.STDOUT)
        while True:
            if self.proc.poll() is not None: sys.exit("server exited early; see server.log")
            try:
                self.http("/health", timeout=2); break
            except Exception:
                if time.time() - t0 > 90: sys.exit("server did not become ready; see server.log")
                time.sleep(0.3)
        self.load_s, self.peak = time.time() - t0, self.rss()
    def http(self, path, body=None, timeout=300):
        req = urllib.request.Request(self.base + path, data=json.dumps(body).encode() if body else None,
                                     headers={"Content-Type": "application/json", "Authorization": "Bearer " + self.key})
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))  # never route localhost via a proxy
        with opener.open(req, timeout=timeout) as r:
            return json.loads(r.read())
    def rss(self):
        out = subprocess.run(["ps", "-o", "rss=", "-p", str(self.proc.pid)], capture_output=True, text=True).stdout.strip()
        return int(out) / 1024 if out else 0.0
    def ask(self, msgs):
        resp = self.http("/v1/chat/completions", {"messages": msgs, "temperature": 0, "seed": 1,
            "max_tokens": 2000 if self.args.reasoning == "on" else 400,
            "response_format": {"type": "json_schema", "json_schema": {"name": "chain", "strict": True, "schema": SCHEMA}}})
        self.peak = max(self.peak, self.rss())
        return (resp["choices"][0]["message"]["content"], resp.get("usage", {}).get("completion_tokens"),
                resp.get("timings", {}).get("predicted_per_second", 0.0))
    def close(self):
        self.proc.terminate(); self.proc.wait(timeout=20); self.log.close()

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--bin", required=True, help="folder holding llama-completion and llama-server")
    ap.add_argument("--model", required=True)
    ap.add_argument("--transport", default="cli", choices=["cli", "server"])
    ap.add_argument("--set", default="test", choices=["dev", "test"])
    ap.add_argument("--prompt", default="v2", choices=["v1", "v2"])
    ap.add_argument("--reasoning", default="off", choices=["off", "on"])
    ap.add_argument("--gpu", action="store_true", help="use the GPU (default: CPU only, which also works inside a sandbox)")
    ap.add_argument("--out")
    args = ap.parse_args()

    llm = Cli(args) if args.transport == "cli" else Server(args)
    cases, rows = json.load(open(HERE / "cases.json"))[args.set], []
    try:
        for c in cases:
            row, t1 = {"id": c["id"], "level": c["level"], "request": c["request"]}, time.time()
            try:
                raw, row["tokens"], tps = llm.ask(messages(c, args.prompt))
                row["seconds"], row["tokens_per_s"] = round(time.time() - t1, 2), round(tps, 1)
                start = raw.index("{", raw.index("</think>") + 8 if "</think>" in raw else 0)
                row["raw"] = raw[start:]
                row["actions"] = json.JSONDecoder().raw_decode(row["raw"])[0]["actions"]
                row["got"] = [run_chain(row["actions"], n) for n in c["names"]]
                row["result"] = "pass" if row["got"] == c["expected"] else "wrong"
            except Exception as e:
                row["result"], row["error"] = "invalid", f"{type(e).__name__}: {e}"
            rows.append(row)
            shown = json.dumps(row["actions"], ensure_ascii=False) if "actions" in row else row.get("error", "")
            print(f"{row['id']} {row['level']:6} {row['result']:7} {row.get('seconds', 0):5.1f}s  {shown}")
            if row["result"] == "wrong": print(f"      got {row['got']}  expected {c['expected']}")
    finally:
        llm.close()

    med = lambda k: sorted(r.get(k) or 0 for r in rows)[len(rows) // 2]
    summary = {"model": Path(args.model).name, "transport": args.transport, "set": args.set, "prompt": args.prompt,
               "reasoning": args.reasoning, "gpu": args.gpu, "load_seconds": round(llm.load_s, 2), "peak_rss_mb": round(llm.peak),
               "passed": sum(r["result"] == "pass" for r in rows), "total": len(rows),
               "invalid": sum(r["result"] == "invalid" for r in rows),
               "by_level": {lv: f"{sum(r['result'] == 'pass' for r in rows if r['level'] == lv)}/{sum(r['level'] == lv for r in rows)}"
                            for lv in ("easy", "medium", "hard")},
               "median_seconds": med("seconds"), "median_tokens": med("tokens"), "median_tokens_per_s": med("tokens_per_s")}
    print(json.dumps(summary, indent=2))
    if args.out:
        json.dump({"summary": summary, "rows": rows}, open(args.out, "w"), indent=1, ensure_ascii=False)

if __name__ == "__main__":
    main()
