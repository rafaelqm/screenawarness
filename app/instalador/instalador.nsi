Unicode true
!include "MUI2.nsh"
!include "x64.nsh"

Name "Tempo de Tela"
OutFile "..\..\TempoDeTela-Instalador.exe"
InstallDir "$PROGRAMFILES64\Tempo de Tela"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\TempoDeTela"
!define RUN "Software\Microsoft\Windows\CurrentVersion\Run"

VIProductVersion "1.0.0.0"
VIAddVersionKey "ProductName" "Tempo de Tela"
VIAddVersionKey "FileDescription" "Instalador do Tempo de Tela"
VIAddVersionKey "FileVersion" "1.0.0"
VIAddVersionKey "LegalCopyright" ""

!define MUI_ICON "..\icone.ico"
!define MUI_UNICON "..\icone.ico"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Abrir e configurar agora"
!define MUI_FINISHPAGE_RUN_FUNCTION AbrirComoUsuario
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "PortugueseBR"

; O Explorer abre o programa na conta de quem está usando o computador, não na
; do administrador que autorizou a instalação.
Function AbrirComoUsuario
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\TempoDeTela.exe"'
FunctionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "O Tempo de Tela precisa do Windows de 64 bits."
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd

Function un.onInit
  SetRegView 64
FunctionEnd

Section
  SetShellVarContext all
  nsExec::Exec 'schtasks /Delete /TN "TempoDeTela" /F'
  Pop $0
  nsExec::Exec 'taskkill /IM TempoDeTela.exe /F'
  Pop $0
  Sleep 700

  SetOutPath "$INSTDIR"
  File "gerado\TempoDeTela.exe"
  File "gerado\tarefa.xml"
  IfFileExists "$EXEDIR\servidor.json" 0 +2
    CopyFiles /SILENT "$EXEDIR\servidor.json" "$INSTDIR\servidor.json"

  WriteRegStr HKLM "${RUN}" "TempoDeTela" '"$INSTDIR\TempoDeTela.exe" --background'
  nsExec::Exec 'schtasks /Create /TN "TempoDeTela" /XML "$INSTDIR\tarefa.xml" /F'
  Pop $0
  ${If} $0 != 0
    DetailPrint "A tarefa agendada não foi criada ($0). O programa ainda abre junto com o Windows."
  ${EndIf}
  Delete "$INSTDIR\tarefa.xml"

  CreateShortcut "$SMPROGRAMS\Tempo de Tela.lnk" "$INSTDIR\TempoDeTela.exe"
  WriteUninstaller "$INSTDIR\Desinstalar.exe"
  WriteRegStr HKLM "${UNINST}" "DisplayName" "Tempo de Tela"
  WriteRegStr HKLM "${UNINST}" "DisplayIcon" "$INSTDIR\TempoDeTela.exe"
  WriteRegStr HKLM "${UNINST}" "DisplayVersion" "1.0.0"
  WriteRegStr HKLM "${UNINST}" "UninstallString" '"$INSTDIR\Desinstalar.exe"'
  WriteRegDWORD HKLM "${UNINST}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  nsExec::Exec 'schtasks /Delete /TN "TempoDeTela" /F'
  Pop $0
  nsExec::Exec 'taskkill /IM TempoDeTela.exe /F'
  Pop $0
  Sleep 700
  DeleteRegValue HKLM "${RUN}" "TempoDeTela"
  DeleteRegKey HKLM "${UNINST}"
  Delete "$SMPROGRAMS\Tempo de Tela.lnk"
  Delete "$INSTDIR\servidor.json"
  Delete "$INSTDIR\TempoDeTela.exe"
  Delete "$INSTDIR\Desinstalar.exe"
  RMDir "$INSTDIR"
SectionEnd
