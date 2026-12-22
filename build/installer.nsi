Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
!include "close-app.nsh"
!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\Manticore"

Name "Manticore"
OutFile "..\bin\Manticore-${VERSION}-windows-${ARCH}-setup.exe"
InstallDir "$PROGRAMFILES64\Manticore"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
VIProductVersion "${NUMERIC}"
VIAddVersionKey "ProductName" "Manticore"
VIAddVersionKey "FileDescription" "Manticore Setup (${ARCH})"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "snowmerak"
!define MUI_ICON "..\bin\icon.ico"
!define MUI_UNICON "..\bin\icon.ico"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  !if "${ARCH}" == "arm64"
    ${IfNot} ${IsNativeARM64}
  !else
    ${IfNot} ${IsNativeAMD64}
  !endif
    MessageBox MB_ICONSTOP "This installer requires Windows ${ARCH}."
    Abort
  ${EndIf}
FunctionEnd

Section "Manticore"
  SetShellVarContext all
  SetRegView 64
  !insertmacro CloseManticore "com.snowmerak.manticore"
  SetOutPath "$INSTDIR"
  File /oname=Manticore.exe "..\bin\Manticore-${ARCH}.exe"
  File "..\bin\wintun\bin\${ARCH}\wintun.dll"
  File /oname=Wintun-LICENSE.txt "..\bin\wintun\LICENSE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Manticore.lnk" "$INSTDIR\Manticore.exe"
  WriteRegStr HKLM "${UNINSTALL}" "DisplayName" "Manticore"
  WriteRegStr HKLM "${UNINSTALL}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTALL}" "Publisher" "snowmerak"
  WriteRegStr HKLM "${UNINSTALL}" "DisplayIcon" "$INSTDIR\Manticore.exe"
  WriteRegStr HKLM "${UNINSTALL}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKLM "${UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTALL}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  SetRegView 64
  !insertmacro CloseManticore "com.snowmerak.manticore"
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "com.snowmerak.manticore"
  ${If} $0 == '"$INSTDIR\Manticore.exe" --autostart'
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "com.snowmerak.manticore"
  ${EndIf}
  Delete "$SMPROGRAMS\Manticore.lnk"
  Delete "$INSTDIR\Manticore.exe"
  Delete "$INSTDIR\wintun.dll"
  Delete "$INSTDIR\Wintun-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "${UNINSTALL}"
SectionEnd
