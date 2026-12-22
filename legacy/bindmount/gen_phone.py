#!/usr/bin/env python3
"""Build the power-saving 'phone' thermal profiles for mi_thermald (AES-128-CBC, key = IV = b"thermalopenssl.h").

  python3 gen_phone.py <dir with the shipped /odm/etc/thermal-*.conf> <out dir>

Writes the three files that sconfig 5 ("phone") can load - thermal-phone.conf, thermal-ind-phone.conf,
thermal-gl-phone.conf - and conf/MANIFEST (name|sha256 of the shipped file|sha256 of the edited file).

Edits (everything else is copied byte for byte):
  SS-CPU0          performance cores (cpu0-5): targets 1555200 / 1555200 / 1363200 from 15 C up
  SS-CPU6          prime cores (cpu6-7): 1017600 (lowest value the shipped profiles use) from 15 C up
  MONITOR-CCC      core parking: cpu7 parked from 15 C, cpu4 and cpu5 too from 52 C (as shipped)
  MONITOR-BOOST_LIMIT  boost limit on from 15 C
  MONITOR-GPU      GPU level 7 from 15 C
  MONITOR-BAT / MONITOR-WIRELESS / SIC-BAT  taken from the matching normal profile, so charging is not slowed
"""
import sys, os, re, hashlib
from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
from cryptography.hazmat.primitives import padding
K = IV = b"thermalopenssl.h"

def dec(d):
    x = Cipher(algorithms.AES(K), modes.CBC(IV)).decryptor()
    p = x.update(d) + x.finalize(); u = padding.PKCS7(128).unpadder(); return u.update(p) + u.finalize()
def enc(p):
    pd = padding.PKCS7(128).padder(); q = pd.update(p) + pd.finalize()
    e = Cipher(algorithms.AES(K), modes.CBC(IV)).encryptor(); return e.update(q) + e.finalize()
def sha(b): return hashlib.sha256(b).hexdigest()

# name of the shipped phone file -> (section prefix, matching normal file)
FILES = {
    "thermal-phone.conf":     ("",      "thermal-normal.conf"),
    "thermal-ind-phone.conf": ("IND-",  "thermal-ind-normal.conf"),
    "thermal-gl-phone.conf":  ("GL-",   "thermal-gl-normal.conf"),
}
CPU0   = (15000, 36000, 45000), (13000, 33000, 42000), (1555200, 1555200, 1363200)
CPU6   = (15000, 36000, 45000), (13000, 33000, 42000), (1017600, 1017600, 1017600)
CCC    = (15000, 52000), (13000, 50000), ("1+0+0", "1+1+1")
BOOST  = (15000,), (13000,), (1,)
GPU    = (15000,), (13000,), (7,)

def split(txt):
    blocks = re.split(r"\n\n(?=\[)", txt)
    out = []
    for b in blocks:
        m = re.match(r"\[([^\]]+)\]", b)
        out.append([m.group(1) if m else None, b])
    return out
def join(blocks): return "\n\n".join(b for _, b in blocks)

def set_stages(block, trig, clr, target):
    ls = block.split("\n")
    for i, l in enumerate(ls):
        k = l.split("\t", 1)[0]
        if k == "trig":   ls[i] = "trig\t" + "\t".join(map(str, trig))
        elif k == "clr":  ls[i] = "clr\t" + "\t".join(map(str, clr))
        elif k == "target": ls[i] = "target\t" + "\t".join(map(str, target))
    return "\n".join(ls)

def build(src, dst):
    os.makedirs(dst, exist_ok=True)
    man = []
    for name, (pfx, normal) in FILES.items():
        raw = open(os.path.join(src, name), "rb").read()
        txt = dec(raw).decode("utf-8")
        assert join(split(txt)) == txt
        nrm = split(dec(open(os.path.join(src, normal), "rb").read()).decode("utf-8"))
        nmap = {n: b for n, b in nrm}
        edits = {"SS-CPU0": CPU0, "SS-CPU6": CPU6, "MONITOR-CCC": CCC, "MONITOR-BOOST_LIMIT": BOOST, "MONITOR-GPU": GPU}
        copy = ("MONITOR-BAT", "MONITOR-WIRELESS", "SIC-BAT")
        blocks = split(txt); done = set()
        ph = pfx + "PHONE-"
        nm = pfx + ("NORMAL-" if pfx else "")
        for blk in blocks:
            n = blk[0]
            if not n or not n.startswith(ph): continue
            suffix = n[len(ph):]
            if suffix in edits:
                blk[1] = set_stages(blk[1], *edits[suffix]); done.add(suffix)
            elif suffix in copy:
                nb = nmap.get(nm + suffix)
                assert nb, (name, suffix, nm + suffix)
                blk[1] = "[" + n + "]" + nb[nb.index("]") + 1:]; done.add(suffix)
        assert done == set(edits) | set(copy), (name, done)
        new = join(blocks).encode("utf-8")
        e = enc(new)
        open(os.path.join(dst, name), "wb").write(e)
        man.append("%s|%s|%s" % (name, sha(raw), sha(e)))
    open(os.path.join(dst, "MANIFEST"), "w").write("\n".join(man) + "\n")
    print("\n".join(man))

if __name__ == "__main__":
    if len(sys.argv) != 3: print(__doc__); sys.exit(2)
    build(sys.argv[1], sys.argv[2])
