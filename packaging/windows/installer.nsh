!macro customInstall
  ExecWait '"$INSTDIR\MTE.exe" --mte-install-path'
!macroend

!macro customUnInstall
  ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-path'
!macroend
