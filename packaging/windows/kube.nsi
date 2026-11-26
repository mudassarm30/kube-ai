; Kube Shell installer for Windows (NSIS 3). Per-user install, no admin rights needed.
; Build: makensis -DVERSION=0.1.0 -DARCH=amd64 -DBIN=..\..\dist\kube-windows-amd64.exe -DOUT=..\..\dist\installers\KubeShell-Setup-0.1.0-amd64.exe kube.nsi
;
; Installs:  %LOCALAPPDATA%\Programs\Kube Shell\kube.exe
; Adds:      Start Menu "Kube Shell", optional desktop shortcut, kube on the user PATH,
;            "Open Kube Shell here" on folders, a Windows Terminal profile, an uninstaller.

Unicode true
!include "MUI2.nsh"
!include "StrFunc.nsh"
${StrRep}
${UnStrRep}

!ifndef VERSION
  !define VERSION "0.1.0"
!endif
!ifndef ARCH
  !define ARCH "amd64"
!endif
!define APP "Kube Shell"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KubeShell"

Name "${APP} ${VERSION}"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\${APP}"
InstallDirRegKey HKCU "Software\KubeShell" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "${APP} ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APP}"
VIAddVersionKey "FileDescription" "${APP} installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "kube contributors"

!define MUI_ICON "..\assets\kube-shell.ico"
!define MUI_UNICON "..\assets\kube-shell.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "This installs ${APP}, a terminal that speaks Kubernetes in English.$\r$\n$\r$\nIt starts with no Kubernetes knowledge and learns each tool (kubectl, kubeadm, helm, ...) the first time you need it.$\r$\n$\r$\nNo administrator rights are needed."
!define MUI_FINISHPAGE_RUN "$INSTDIR\kube.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open ${APP} now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section "${APP} (required)" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"
  File "/oname=kube.exe" "${BIN}"
  File "/oname=kube-shell.ico" "..\assets\kube-shell.ico"
  File "/oname=README.md" "..\..\README.md"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  ; Start Menu
  CreateDirectory "$SMPROGRAMS\${APP}"
  CreateShortcut "$SMPROGRAMS\${APP}\${APP}.lnk" "$INSTDIR\kube.exe" "" "$INSTDIR\kube-shell.ico" 0 SW_SHOWNORMAL "" "Kubernetes in English"
  CreateShortcut "$SMPROGRAMS\${APP}\Uninstall ${APP}.lnk" "$INSTDIR\uninstall.exe"

  ; Add/Remove Programs
  WriteRegStr HKCU "Software\KubeShell" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "kube contributors"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\kube-shell.ico"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1

  ; First-run setup in the background: creates %USERPROFILE%\.kube-ai and records tools already installed.
  nsExec::Exec '"$INSTDIR\kube.exe" init'
SectionEnd

Section "Add kube to PATH" SecPath
  ReadRegStr $0 HKCU "Environment" "Path"
  StrCmp $0 "" 0 +3
    WriteRegExpandStr HKCU "Environment" "Path" "$INSTDIR"
    Goto done
  ; avoid adding it twice on reinstall
  ${StrRep} $1 "$0" "$INSTDIR" ""
  StrCmp $1 $0 0 done
    WriteRegExpandStr HKCU "Environment" "Path" "$0;$INSTDIR"
  done:
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=5000
SectionEnd

Section "Desktop shortcut" SecDesktop
  CreateShortcut "$DESKTOP\${APP}.lnk" "$INSTDIR\kube.exe" "" "$INSTDIR\kube-shell.ico" 0 SW_SHOWNORMAL "" "Kubernetes in English"
SectionEnd

Section "Open Kube Shell here (folder menu)" SecContext
  WriteRegStr HKCU "Software\Classes\Directory\Background\shell\KubeShell" "" "Open ${APP} here"
  WriteRegStr HKCU "Software\Classes\Directory\Background\shell\KubeShell" "Icon" "$INSTDIR\kube-shell.ico"
  WriteRegStr HKCU "Software\Classes\Directory\Background\shell\KubeShell\command" "" '"$INSTDIR\kube.exe" shell --cd "%V"'
  WriteRegStr HKCU "Software\Classes\Directory\shell\KubeShell" "" "Open ${APP} here"
  WriteRegStr HKCU "Software\Classes\Directory\shell\KubeShell" "Icon" "$INSTDIR\kube-shell.ico"
  WriteRegStr HKCU "Software\Classes\Directory\shell\KubeShell\command" "" '"$INSTDIR\kube.exe" shell --cd "%1"'
SectionEnd

Section "Windows Terminal profile" SecWT
  ; Windows Terminal picks up JSON fragments from this folder; Kube Shell then appears in its new-tab menu.
  CreateDirectory "$LOCALAPPDATA\Microsoft\Windows Terminal\Fragments\Kube Shell"
  ${StrRep} $2 "$INSTDIR" "\" "\\"
  FileOpen $3 "$LOCALAPPDATA\Microsoft\Windows Terminal\Fragments\Kube Shell\kube-shell.json" w
  FileWrite $3 '{"profiles":[{"name":"${APP}","commandline":"\"$2\\kube.exe\"","icon":"$2\\kube-shell.ico","startingDirectory":"%USERPROFILE%"}]}'
  FileClose $3
SectionEnd

LangString DESC_Core ${LANG_ENGLISH} "The kube program and the Kube Shell."
LangString DESC_Path ${LANG_ENGLISH} "Lets you run kube from any terminal (cmd, PowerShell, Windows Terminal)."
LangString DESC_Desktop ${LANG_ENGLISH} "A Kube Shell icon on the desktop."
LangString DESC_Context ${LANG_ENGLISH} "Right-click a folder to open Kube Shell in it."
LangString DESC_WT ${LANG_ENGLISH} "Adds Kube Shell to Windows Terminal's new-tab menu."
!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecCore} $(DESC_Core)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecPath} $(DESC_Path)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} $(DESC_Desktop)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecContext} $(DESC_Context)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecWT} $(DESC_WT)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  Delete "$INSTDIR\kube.exe"
  Delete "$INSTDIR\kube-shell.ico"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${APP}\${APP}.lnk"
  Delete "$SMPROGRAMS\${APP}\Uninstall ${APP}.lnk"
  RMDir "$SMPROGRAMS\${APP}"
  Delete "$DESKTOP\${APP}.lnk"
  RMDir /r "$LOCALAPPDATA\Microsoft\Windows Terminal\Fragments\Kube Shell"
  DeleteRegKey HKCU "Software\Classes\Directory\Background\shell\KubeShell"
  DeleteRegKey HKCU "Software\Classes\Directory\shell\KubeShell"
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "Software\KubeShell"
  ; take kube's folder back off the user PATH
  ReadRegStr $0 HKCU "Environment" "Path"
  ${UnStrRep} $0 "$0" ";$INSTDIR" ""
  ${UnStrRep} $0 "$0" "$INSTDIR;" ""
  ${UnStrRep} $0 "$0" "$INSTDIR" ""
  WriteRegExpandStr HKCU "Environment" "Path" "$0"
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=5000
  ; %USERPROFILE%\.kube-ai (installed tools, bundles, history, audit log) is kept on purpose.
SectionEnd
