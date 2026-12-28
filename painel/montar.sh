#!/bin/sh
# Junta tudo em painel/publico/index.html, um arquivo só, pronto para abrir ou hospedar.
cd "$(dirname "$0")" && python3 - <<'PY'
read = lambda p: open(p, encoding="utf-8").read()
page = read("fonte.html")
for mark, path in (("/*ESTILO*/", "../app/web/estilo.css"), ("/*RELATORIO*/", "../app/web/relatorio.js"), ("/*PAINEL*/", "painel.js")):
    assert page.count(mark) == 1, mark
    page = page.replace(mark, "\n" + read(path))
open("publico/index.html", "w", encoding="utf-8").write(page)
PY
