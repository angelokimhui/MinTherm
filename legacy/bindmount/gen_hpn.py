#!/usr/bin/env python3
"""Build the edited 'hp-normal' (sconfig 500) thermal profiles for mi_thermald.

  python3 gen_hpn.py <dir with the shipped /odm/etc/thermal-*.conf> <out dir>

Writes thermal-hp-normal.conf, thermal-ind-hp-normal.conf, thermal-gl-hp-normal.conf and APPENDS their lines to
<out dir>/MANIFEST (name|sha256 shipped|sha256 edited).

Edits (everything else, all charging/battery/wireless tables included, is copied byte for byte):
  SS-CPU0 / SS-CPU6   (v4.22) no cap below 40 C, then the smooth curve in STAGES below (stock normal's steps shifted up about 6 C,
                      last stage at 50 C); all values already occur in the shipped profiles
  MONITOR-GPU         GPU level 1 (the level normal and nolimits use) instead of 2
"""
import sys, os, re
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from gen_phone import dec, enc, sha, split, join, set_stages

FILES = {"thermal-hp-normal.conf": ("", "thermal-hp-mgame.conf"),
         "thermal-ind-hp-normal.conf": ("IND-", "thermal-ind-hp-mgame.conf"),
         "thermal-gl-hp-normal.conf": ("GL-", "thermal-gl-hp-mgame.conf")}

TRIG = [40000, 42000, 44000, 46000, 48000, 50000]
CLR  = [t - 2000 for t in TRIG]
STAGES = {"SS-CPU6": [2841600, 2246400, 1958400, 1689600, 1401600, 1017600],
          "SS-CPU0": [2745600, 2227200, 1785600, 1363200, 1152000, 960000]}

def field(b, k):
    for l in b.split("\n"):
        if l.split("\t", 1)[0] == k: return l.split("\t")[1:]
    raise KeyError(k)

def build(src, dst):
    os.makedirs(dst, exist_ok=True)
    man = []
    for name, (pfx, game) in FILES.items():
        raw = open(os.path.join(src, name), "rb").read()
        txt = dec(raw).decode(); assert join(split(txt)) == txt
        gm = {n: b for n, b in split(dec(open(os.path.join(src, game), "rb").read()).decode())}
        hp, gp = pfx + "HP-NORMAL-", pfx + "HP-MGAME-"
        blocks = split(txt); done = set()
        for blk in blocks:
            n = blk[0]
            if not n or not n.startswith(hp): continue
            s = n[len(hp):]
            if s in ("SS-CPU0", "SS-CPU6"):
                blk[1] = set_stages(blk[1], TRIG, CLR, STAGES[s]); done.add(s)
            elif s == "MONITOR-GPU":
                blk[1] = set_stages(blk[1], field(blk[1], "trig"), field(blk[1], "clr"), ["1"]); done.add(s)
        assert done == {"SS-CPU0", "SS-CPU6", "MONITOR-GPU"}, (name, done)
        e = enc(join(blocks).encode())
        open(os.path.join(dst, name), "wb").write(e)
        man.append("%s|%s|%s" % (name, sha(raw), sha(e)))
    p = os.path.join(dst, "MANIFEST")
    old = [l for l in open(p).read().split("\n") if l and "hp-normal" not in l] if os.path.exists(p) else []
    open(p, "w").write("\n".join(old + man) + "\n")
    print("\n".join(man))

if __name__ == "__main__":
    if len(sys.argv) != 3: print(__doc__); sys.exit(2)
    build(sys.argv[1], sys.argv[2])
