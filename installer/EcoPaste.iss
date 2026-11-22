#ifndef MyAppVersion
  #define MyAppVersion "2.0.0-alpha.2"
#endif
#ifndef ExePath
  #define ExePath "..\target\release\EcoPaste.exe"
#endif
#ifndef OutputDir
  #define OutputDir "..\dist"
#endif

[Setup]
AppId={{E2C0A57E-11A4-4D78-9A42-9C7C9D0A2026}
AppName=EcoPaste
AppVersion={#MyAppVersion}
AppPublisher=EcoPaste Contributors
DefaultDirName={localappdata}\Programs\EcoPaste
DefaultGroupName=EcoPaste
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
SetupIconFile=..\assets\icons\ecopaste.ico
UninstallDisplayIcon={app}\EcoPaste.exe
UninstallDisplayName=EcoPaste
OutputDir={#OutputDir}
OutputBaseFilename=EcoPaste-{#MyAppVersion}-windows-x64-setup
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Additional shortcuts:"; Flags: unchecked

[Files]
; Single standalone native binary — zero DLLs, zero runtime folders!
Source: "{#ExePath}"; DestDir: "{app}"; DestName: "EcoPaste.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\EcoPaste"; Filename: "{app}\EcoPaste.exe"
Name: "{autodesktop}\EcoPaste"; Filename: "{app}\EcoPaste.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\EcoPaste.exe"; Description: "Launch EcoPaste"; Flags: nowait postinstall skipifsilent
