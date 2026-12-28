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
cd instalador && makensis -V2 instalador.nsi
