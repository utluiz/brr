# Uses the app's script for Files (Nautilus) as Files does: python3
# files_menu.py SCRIPT [LANGUAGES]. It loads the script with the bindings of
# the package python3-nautilus, asks it for the entries of the right-click
# menu, and chooses them. LANGUAGES is a list, as JSON, of what a system says
# of its language ("env") and what the entry is then called ("label").
# Status 77: the bindings are not here, so nothing was tried.
import importlib.util
import json
import os
import stat
import sys
import tempfile
import time

try:
    import gi
except ImportError:
    print("no Python bindings of GObject here")
    sys.exit(77)

# The loader of python3-nautilus asks for the bindings of the Files it is in,
# before any script.
for version in ("4.1", "4.0", "3.0"):
    try:
        gi.require_version("Nautilus", version)
        break
    except ValueError:
        continue
else:
    print("no bindings of Nautilus here")
    sys.exit(77)
from gi.repository import Gio, Nautilus  # noqa: E402



def speaks(env):  # the system says this, and nothing else, of its language
    for name in ("LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"):
        os.environ.pop(name, None)
    os.environ.update(env)


speaks({})  # English, until a language is tried
spec = importlib.util.spec_from_file_location("brr_nautilus", sys.argv[1])
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
providers = [v for v in vars(module).values() if isinstance(v, type) and issubclass(v, Nautilus.MenuProvider)]
assert len(providers) == 1, providers
provider = providers[0]()
# Files asks a script for no more than the script answers.
asked = sorted(v.get_name() for v in Nautilus.MenuProvider.__info__.get_vfuncs())
assert asked == ["get_background_items", "get_file_items"], asked


class Item:  # what Files hands over: something that has a place
    def __init__(self, path=None, uri=None):
        self.path, self.uri = path, uri

    def get_location(self):
        return Gio.File.new_for_uri(self.uri) if self.uri else Gio.File.new_for_path(self.path)


# A program of the app's name, first on the PATH, that writes down what it is started with.
work = tempfile.mkdtemp()
said = os.path.join(work, "said")
program = os.path.join(work, "bin", "brr-gui")
os.makedirs(os.path.dirname(program))
with open(program, "w") as f:
    f.write('#!/bin/sh\nprintf "%s" "$1" > "' + said + '.new" && mv "' + said + '.new" "' + said + '"\n')
os.chmod(program, os.stat(program).st_mode | stat.S_IEXEC)
os.environ["PATH"] = os.path.dirname(program) + os.pathsep + os.environ["PATH"]


def chosen(item, want):
    if os.path.exists(said):
        os.remove(said)
    item.activate()
    for _ in range(400):  # the app is another program: it writes when it gets to
        if os.path.exists(said):
            break
        time.sleep(0.025)
    got = open(said).read() if os.path.exists(said) else None
    assert got == want, (got, want)


two = provider.get_file_items([Item("/tmp/my photos/a.jpg"), Item("/tmp/my photos/b.jpg")])
assert len(two) == 1 and isinstance(two[0], Nautilus.MenuItem) and two[0].props.label == "Rename with brr", two
chosen(two[0], "/tmp/my photos/a.jpg")
assert provider.get_file_items([]) == []
assert provider.get_file_items([Item(uri="trash:///")]) == []
older = provider.get_file_items(object(), [Item("/tmp/my photos")])  # Files before 43: its window comes first
assert len(older) == 1
chosen(older[0], "/tmp/my photos")
shown = provider.get_background_items(Item("/tmp/music"))
assert len(shown) == 1 and shown[0].props.label == "Rename with brr"
chosen(shown[0], "/tmp/music")
assert provider.get_background_items(Item(uri="trash:///")) == []

# The entry is in the system's language.
languages = json.loads(sys.argv[2]) if len(sys.argv) > 2 else []
for language in languages:
    speaks(language["env"])
    for item in provider.get_background_items(Item("/tmp/music")) + provider.get_file_items([Item("/tmp/music/a.mp3")]):
        assert item.props.label == language["label"], (language["env"], item.props.label, language["label"])
print("bindings of Nautilus " + version + ": an entry for the items selected and for the folder shown, none for the trash; "
      "choosing it starts the app with the path; its words are the right ones for " + str(len(languages)) + " settings of the system's language")
