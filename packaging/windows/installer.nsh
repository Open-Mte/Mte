!macro customInstall
  ExecWait '"$INSTDIR\MTE.exe" --mte-install-path'
  ExecWait '"$INSTDIR\MTE.exe" --mte-install-context-menu'
!macroend

!macro customUnInstall
  ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-path'
  ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-context-menu'
!macroend
