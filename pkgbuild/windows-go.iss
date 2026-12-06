; The supported build (bin/package-go-windows.ps1) passes /DAppVersion from
; internal/version/version.go. Refuse a bare ISCC run rather than embed a second
; hand-maintained copy of the release string.
#ifndef AppVersion
  #error AppVersion is not defined; build the installer with bin/package-go-windows.ps1
#endif

[Setup]
AppId={{9F2B7C64-3D21-4A0E-9C8B-6E4D1F7A2B55}
AppName=Lore
AppVersion={#AppVersion}
AppPublisher=MadeBySaints
DefaultDirName={localappdata}\Programs\LoreGo
DefaultGroupName=Lore
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
UninstallDisplayIcon={app}\lore-desktop.exe
SetupIconFile=lore.ico
OutputDir=..\build\installer
OutputBaseFilename=LoreGo-Setup-{#AppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
SetupLogging=yes

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; Flags: checkedonce

[Files]
Source: "..\build\release\lore.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\release\lore-desktop.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Lore"; Filename: "{app}\lore-desktop.exe"; WorkingDir: "{app}"; AppUserModelID: "MadeBySaints.LoreGo"
Name: "{userdesktop}\Lore"; Filename: "{app}\lore-desktop.exe"; WorkingDir: "{app}"; AppUserModelID: "MadeBySaints.LoreGo"; Tasks: desktopicon

[Run]
Filename: "{app}\lore-desktop.exe"; Description: "Open Lore and connect a project"; Flags: nowait postinstall skipifsilent
