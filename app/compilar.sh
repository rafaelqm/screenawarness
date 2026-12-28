#!/bin/sh
# Gera TempoDeTela-Instalador.exe e painel/publico/index.html. Precisa de Go, Python 3 e
# NSIS (makensis); funciona em Linux e Mac. O ícone e a versão do programa estão
# em rsrc_windows_amd64.syso, criado com
# "go run github.com/tc-hib/go-winres@latest make --arch amd64".
set -e
cd "$(dirname "$0")"
sh ../painel/montar.sh
go test ./core
mkdir -p instalador/gerado
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o instalador/gerado/TempoDeTela.exe .
# O Agendador de Tarefas espera o XML em UTF-16.
iconv -f UTF-8 -t UTF-16 instalador/tarefa.xml > instalador/gerado/tarefa.xml
(cd instalador && makensis -V2 instalador.nsi)
# Cópias que o painel oferece para baixar.
python3 - <<'PY'
import shutil, zipfile
exe, site = "../TempoDeTela-Instalador.exe", "../painel/publico/"
shutil.copyfile(exe, site + "instalador.exe")
with zipfile.ZipFile(site + "instalador.zip", "w", zipfile.ZIP_DEFLATED) as z:
    z.write(exe, "TempoDeTela-Instalador.exe")
    # O Bloco de Notas mostra os acentos certos com BOM e fim de linha do Windows.
    text = open("../painel/instrucoes.txt", encoding="utf-8").read()
    z.writestr("COMO INSTALAR.txt", text.replace("\n", "\r\n").encode("utf-8-sig"))
PY
