"""Every language has to say everything that English says, with the same places to fill in: python check-words.py"""
import glob, json, os, re, sys
here = os.path.join(os.path.dirname(os.path.abspath(__file__)), "words")
read = lambda name: json.load(open(os.path.join(here, name + ".json"), encoding="utf-8"))
english, bad = read("en"), 0
base = {k for k in english if not k.endswith(".pc")}
for path in sorted(glob.glob(os.path.join(here, "*.json"))):
    name = os.path.basename(path)[:-5]
    words = read(name)
    for k in sorted(base - set(words)):
        print(name, "misses", k); bad += 1
    for k, text in words.items():
        want = english.get(k) or english.get(k.replace(".pc", ""))
        if want is None:
            print(name, "has an unknown text", k); bad += 1
        elif set(re.findall(r"\{\d\}", text)) != set(re.findall(r"\{\d\}", want)):
            print(name, "has other places in", k); bad += 1
    if len(words["sizes"].split()) != 5:
        print(name, "needs five units"); bad += 1
sys.exit(bad > 0)
