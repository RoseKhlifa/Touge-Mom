Unicode true
## The x64 and ARM64 programs carry the same interface and fonts; solid LZMA
## with a dictionary larger than one program stores those bytes once.
SetCompressor /SOLID lzma
SetCompressorDictSize 64

## The 头歌妈妈 installer, built by ..\package.ps1, which passes:
##   INFO_PRODUCTVERSION       the version, from VERSION
##   ARG_WAILS_AMD64_BINARY    the x64 program
##   ARG_WAILS_ARM64_BINARY    the ARM64 program
##   ARG_ICON                  the icon
##   ARG_OUTFILE               the installer to write
## It installs for the current user, so it never asks for administrator rights,
## adds the WebView2 Runtime when the computer lacks it, and puts shortcuts on
## the Start menu and the desktop. The student's settings and records in
## %APPDATA%\TougeMom stay when it is uninstalled.

!define WAILS_INSTALL_SCOPE "user"
!define REQUEST_EXECUTION_LEVEL "user"
!define WAILS_WIN10_REQUIRED "头歌妈妈需要 Windows 10 或更新的系统。"
!define WAILS_ARCHITECTURE_NOT_SUPPORTED "头歌妈妈不支持这台电脑的处理器。"
!define WAILS_INSTALL_WEBVIEW_DETAILPRINT "正在安装 WebView2 运行时……"
## The lock a running copy holds (Wails' single-instance lock for mom.touge.client).
!define RUNNING_LOCK "wails-app-mom.touge.client-sim"

!include "wails_tools.nsh"
!include "LogicLib.nsh"

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} 安装程序"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true

!include "MUI2.nsh"

!define MUI_ICON "${ARG_ICON}"
!define MUI_UNICON "${ARG_ICON}"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "打开头歌妈妈"
!define MUI_UNCONFIRMPAGE_TEXT_TOP "将从这台电脑卸载头歌妈妈。你的设置和作业记录保留在 $APPDATA\TougeMom，不需要的话可以手动删除。"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

Name "${INFO_PRODUCTNAME}"
OutFile "${ARG_OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\${INFO_PROJECTNAME}"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
ShowInstDetails nevershow
ShowUninstDetails nevershow

## waitUntilClosed keeps the installer from replacing or removing the program
## while it runs: it asks the student to quit 头歌妈妈 first.
!macro waitUntilClosed
    ${Do}
        System::Call 'kernel32::OpenMutexW(i 0x00100000, i 0, w "${RUNNING_LOCK}") i .r0'
        ${If} $0 = 0
            ${Break}
        ${EndIf}
        System::Call 'kernel32::CloseHandle(i r0)'
        MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "头歌妈妈正在运行。请先退出头歌妈妈，再点“重试”。" /SD IDCANCEL IDRETRY +2
        Quit
    ${Loop}
!macroend

Function .onInit
    !insertmacro wails.checkArchitecture
    !insertmacro waitUntilClosed
FunctionEnd

Function un.onInit
    !insertmacro waitUntilClosed
FunctionEnd

Section
    !insertmacro wails.setShellContext
    !insertmacro wails.webview2runtime

    SetOutPath $INSTDIR
    !insertmacro wails.files

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortcut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.writeUninstaller
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    ## Only what the installer put there: the folder may hold the student's
    ## own files if they chose it.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ## What in-app updates leave beside it (desktop/updates_files.go): the
    ## replaced program renamed aside, the backup of a swap, and downloads
    ## that were never installed.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}.old.*"
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}.bak"
    FindFirst $0 $1 "$INSTDIR\wails-update-*"
    update_leftovers:
        StrCmp $1 "" update_leftovers_done
        RMDir /r "$INSTDIR\$1"
        FindNext $0 $1
        Goto update_leftovers
    update_leftovers_done:
    FindClose $0
    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
    !insertmacro wails.deleteUninstaller
    RMDir $INSTDIR

    ## The window's browser cache and an unfinished update download
    ## (desktop/main.go webViewDataPath and updateCacheDir).
    RMDir /r "$LOCALAPPDATA\TougeMom\WebView2"
    RMDir /r "$LOCALAPPDATA\TougeMom\update-download"
    RMDir "$LOCALAPPDATA\TougeMom"

    ## What system notifications registered for the program (Wails'
    ## notifications service, desktop/background.go): its notification
    ## activator, named by a random GUID, the icon the notifications show and
    ## the notification categories.
    ReadRegStr $0 HKCU "Software\Classes\AppUserModelId\${INFO_PRODUCTNAME}" "CustomActivator"
    ${If} $0 != ""
        DeleteRegKey HKCU "Software\Classes\CLSID\$0"
        Delete "$TEMP\${INFO_PRODUCTNAME}$0.png"
    ${EndIf}
    DeleteRegKey HKCU "Software\Classes\AppUserModelId\${INFO_PRODUCTNAME}"
    DeleteRegKey HKCU "Software\${INFO_PRODUCTNAME}\NotificationCategories"
    DeleteRegKey /ifempty HKCU "Software\${INFO_PRODUCTNAME}"
SectionEnd
