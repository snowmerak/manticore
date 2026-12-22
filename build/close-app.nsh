!include "LogicLib.nsh"
!include "WinMessages.nsh"

; Test write access without creating, truncating or renaming either file.
!macro CheckReplaceable file
  ${If} ${FileExists} "$INSTDIR\${file}"
    System::Call 'kernel32::CreateFileW(w "$INSTDIR\${file}", i 0x40000000, i 7, p 0, i 3, i 0, p 0) p .r5'
    ${If} $5 == -1
      Goto locked
    ${EndIf}
    System::Call 'kernel32::CloseHandle(p r5)'
  ${EndIf}
!macroend

; Wails 3.1 uses a message-only window for its single-instance ID. Only
; close the main-thread window owned by that same process. WM_CLOSE on
; the visible webview just hides it in the tray, including in older builds.
!macro CloseManticore id
  DetailPrint "Checking for a running copy of Manticore..."
  retryClose:
    StrCpy $6 100
  checkRunning:
    System::Call 'user32::FindWindowExW(p -3, p 0, w "wails-app-${id}-sic", w "wails-app-${id}-siw") p .r0'
    ${If} $0 != 0
      System::Call 'user32::GetWindowThreadProcessId(p r0, *i .r1)'
      ${If} $1 == 0
        Goto locked
      ${EndIf}
      StrCpy $2 0
      ${Do}
        System::Call 'user32::FindWindowExW(p 0, p r2, w "WailsWebviewWindow", w "__wails_hidden_mainthread") p .r2'
        ${If} $2 == 0
          Goto locked
        ${EndIf}
        System::Call 'user32::GetWindowThreadProcessId(p r2, *i .r3)'
      ${LoopUntil} $3 = $1
      ; SYNCHRONIZE only. Let the app stop its routing helper and clean up.
      System::Call 'kernel32::OpenProcess(i 0x100000, i 0, i r1) p .r4'
      ${If} $4 == 0
        Goto locked
      ${EndIf}
      DetailPrint "Closing Manticore and waiting for network cleanup..."
      System::Call 'user32::PostMessageW(p r2, i ${WM_CLOSE}, p 0, p 0) i .r5'
      ${If} $5 != 0
        System::Call 'kernel32::WaitForSingleObject(p r4, i 25000) i .r5'
      ${Else}
        StrCpy $5 -1
      ${EndIf}
      System::Call 'kernel32::CloseHandle(p r4)'
      ${If} $5 != 0
        Goto busy
      ${EndIf}
    ${EndIf}
    !insertmacro CheckReplaceable "Manticore.exe"
    !insertmacro CheckReplaceable "wintun.dll"
    Goto ready
  locked:
    ; A helper may still be releasing the executable or DLL.
    Sleep 100
    IntOp $6 $6 - 1
    IntCmp $6 0 busy busy checkRunning
  busy:
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Manticore is still running or its files are in use. Quit it from the tray, then click Retry." /SD IDCANCEL IDRETRY retryClose
    SetErrorLevel 2
    Abort "Manticore files are still in use. No files were changed."
  ready:
!macroend
