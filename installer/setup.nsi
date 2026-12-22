; Voltage Deck setup wizard. Build: makensis -DVERSION=x.y.z -DAPPEXE=path setup.nsi
; The app installs itself (per user, no admin): this wizard shows the license, puts the app in place by running
; it once, and finishes. Uninstall stays in Windows Settings → Apps, handled by the app.
Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!ifndef VERSION
  !error "pass -DVERSION=x.y.z"
!endif
!ifndef APPEXE
  !error "pass -DAPPEXE=path\to\Voltage Deck.exe"
!endif

Name "Voltage Deck ${VERSION}"
Caption "Voltage Deck ${VERSION} Setup"
OutFile "Voltage-Deck-Setup-${VERSION}.exe"
Icon "..\app\build\app.ico"
BrandingText "BrokenV0lt · Voltage Deck ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Voltage Deck"
VIAddVersionKey "CompanyName" "BrokenV0lt"
VIAddVersionKey "FileDescription" "Voltage Deck Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "© 2026 BrokenV0lt. MIT License."

!include "MUI2.nsh"
!define MUI_ICON "..\app\build\app.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "sidebar.bmp"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Welcome to Voltage Deck ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Voltage Deck sets up and runs your 12-key Voltage Deck: keys for OBS, Twitch, sounds, hotkeys and more.$\r$\n$\r$\nIt installs for your Windows account only, so you don't need an administrator password. It updates itself when a new version comes out.$\r$\n$\r$\nClick Next to continue."
!define MUI_FINISHPAGE_TITLE "Voltage Deck is installed"
!define MUI_FINISHPAGE_TEXT "Voltage Deck is open now, and it's in your Start menu and on your desktop.$\r$\n$\r$\nPlug in your deck and click Set up deck in the app if it asks."
!define MUI_FINISHPAGE_LINK "Every version and what's new"
!define MUI_FINISHPAGE_LINK_LOCATION "https://brokenv0lt.github.io/voltage-deck/"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\LICENSE"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_LANGUAGE "English"

Section "Voltage Deck"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=Voltage Deck.exe" "${APPEXE}"
  DetailPrint "Installing Voltage Deck ${VERSION}…"
  ; the app copies itself to %LOCALAPPDATA%\Programs\Voltage Deck, makes the shortcuts and opens the installed copy
  ExecWait '"$PLUGINSDIR\Voltage Deck.exe" --setup' $0
  IfFileExists "$LOCALAPPDATA\Programs\Voltage Deck\Voltage Deck.exe" done
    MessageBox MB_ICONEXCLAMATION "Voltage Deck couldn't finish installing. Try again, or download Voltage-Deck-${VERSION}.exe and double-click it."
    Abort
  done:
  DetailPrint "Done."
SectionEnd
