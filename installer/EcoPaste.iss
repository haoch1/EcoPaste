#ifndef MyAppVersion
  #define MyAppVersion "1.0.0"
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
AppVerName=EcoPaste {#MyAppVersion}
AppPublisher=EcoPaste
AppPublisherURL=https://github.com/haoch1/EcoPaste
AppSupportURL=https://github.com/haoch1/EcoPaste/issues
DefaultDirName={localappdata}\Programs\EcoPaste
DefaultGroupName=EcoPaste
DisableWelcomePage=no
DisableDirPage=no
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
AppMutex=Local\EcoPasteGpuiSingleInstanceV2
CloseApplications=yes
CloseApplicationsFilter=*.exe
RestartApplications=no
SetupIconFile=..\assets\icons\ecopaste.ico
WizardImageFile=wizard-banner.bmp
WizardSmallImageFile=wizard-small.bmp
WizardImageStretch=yes
WizardResizable=no
UninstallDisplayIcon={app}\EcoPaste.exe
UninstallDisplayName=EcoPaste
OutputDir={#OutputDir}
OutputBaseFilename=EcoPaste-{#MyAppVersion}-windows-x64-setup
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Messages]
SetupWindowTitle=安装 %1
UninstallAppTitle=卸载 %1
UninstallAppFullTitle=卸载 %1
ButtonBack=< 上一步
ButtonNext=下一步 >
ButtonInstall=立即安装
ButtonFinish=完成
ButtonCancel=取消
ButtonBrowse=浏览...
WelcomeLabel1=欢迎安装 [name]
WelcomeLabel2=即将安装 [name/ver] — Windows 原生剪贴板管理工具。%n%n安装完成后按 Alt+Q 即可随时唤起剪贴板历史。点击「下一步」继续。
WizardSelectDir=选择安装位置
SelectDirDesc=选择 [name] 的安装目录
SelectDirLabel3=安装程序将把 [name] 安装到以下文件夹。
SelectDirBrowseLabel=点击「下一步」继续，或点击「浏览」更换安装目录。
WizardSelectTasks=选择附加选项
SelectTasksDesc=配置启动方式与快捷方式
SelectTasksLabel2=勾选您希望在安装 [name] 时执行的附加选项：
WizardInstalling=正在安装
InstallingLabel=正在安装 [name]，请稍候...
FinishedHeadingLabel=[name] 安装完成
FinishedLabelNoIcons=[name] 已成功安装到您的计算机。
FinishedLabel=[name] 已成功安装到您的计算机。按 Alt+Q 可随时唤起剪贴板面板。
ClickFinish=点击「完成」关闭安装向导。
ConfirmUninstall=确定要彻底卸载 %1 及其本地剪贴板数据与启动项吗？
UninstalledAll=%1 及所有本地数据和启动项已彻底清理完成。

[Tasks]
Name: "autostart"; Description: "开机自启动（推荐，后台静默驻留托盘）"; GroupDescription: "附加选项："
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加选项："

[Files]
Source: "{#ExePath}"; DestDir: "{app}"; DestName: "EcoPaste.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\EcoPaste"; Filename: "{app}\EcoPaste.exe"; IconFilename: "{app}\EcoPaste.exe"
Name: "{autodesktop}\EcoPaste"; Filename: "{app}\EcoPaste.exe"; IconFilename: "{app}\EcoPaste.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "EcoPaste"; ValueData: """{app}\EcoPaste.exe"" --silent"; Flags: uninsdeletevalue; Tasks: autostart

[Run]
Filename: "{app}\EcoPaste.exe"; Description: "立即启动 EcoPaste"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
Type: filesandordirs; Name: "{localappdata}\EcoPaste"
Type: files; Name: "{app}\ecopaste.db"
Type: files; Name: "{app}\ecopaste.db-wal"
Type: files; Name: "{app}\ecopaste.db-shm"
Type: files; Name: "{app}\data-location"
Type: filesandordirs; Name: "{app}\cas"
Type: dirifempty; Name: "{app}"

[Code]
procedure StopRunningEcoPaste;
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM EcoPaste.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(250);
end;

function InitializeSetup(): Boolean;
begin
  StopRunningEcoPaste;
  Result := True;
end;

function InitializeUninstall(): Boolean;
begin
  StopRunningEcoPaste;
  Result := True;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
  begin
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', 'EcoPaste');
  end;
end;