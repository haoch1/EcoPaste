#ifndef MyAppVersion
  #define MyAppVersion "2.0.0-alpha.1"
#endif
#ifndef SourceDir
  #define SourceDir "..\EcoPaste.WinUI\bin\x64\Release\net8.0-windows10.0.19041.0\win-x64"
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
OutputDir={#OutputDir}
OutputBaseFilename=EcoPaste-{#MyAppVersion}-windows-x64-setup
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
UninstallDisplayName=EcoPaste

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Additional shortcuts:"; Flags: unchecked

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\EcoPaste"; Filename: "{app}\EcoPaste.WinUI.exe"
Name: "{autodesktop}\EcoPaste"; Filename: "{app}\EcoPaste.WinUI.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\EcoPaste.WinUI.exe"; Description: "Launch EcoPaste"; Flags: nowait postinstall skipifsilent
