"""Updates entries of the test map. Run it in backend-go with lines on standard input:

    CLASS|STATUS|internal/a/a_test.go,parity/a.py|what is missing"""
import re, sys
p='parity/test-map.toml'
s=open(p).read()
def mark(name,status,go,reason=''):
    global s
    m=re.search(r'\[\[class\]\]\njava = "[\w.]*\.'+name+r'"\n(?:.+\n)*',s)
    assert m,name
    b=m[0]
    keep=[l for l in b.splitlines() if l.split(' =')[0] in('[[class]]','java','module','kind')]
    keep.append(f'status = "{status}"')
    if go: keep.append('go = ['+', '.join(f'"{g}"' for g in go.split(','))+']')
    if reason: keep.append(f'reason = "{reason}"')
    s=s.replace(b,'\n'.join(keep)+'\n')
for line in sys.stdin:
    if line.strip(): mark(*[x.strip() for x in line.strip().split('|')])
open(p,'w').write(s)
