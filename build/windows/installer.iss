; MyPlayerGO installer (Inno Setup 7). Built by scripts\build-installer.ps1, which
; passes AppVersion (0.1.0 or 0.2.0-beta.1), NumericVersion (0.1.0),
; PackageDir (the staged program folder) and OutputDir.
;
; Per-user: installs into %LOCALAPPDATA%\Programs\MyPlayerGO without UAC, so
; the app can update itself (the update helper runs this file with /SILENT
; /UPDATE /DIR=...). User data lives in %APPDATA%\MyPlayerGO, never here.

#ifndef AppVersion
  #error AppVersion is required
#endif
#ifndef NumericVersion
  #define NumericVersion AppVersion
#endif
#ifndef PackageDir
  #error PackageDir is required
#endif
#ifndef OutputDir
  #error OutputDir is required
#endif

[Setup]
; Never change AppId: installed copies are found and updated by it.
AppId={{C5EE5FB5-84B8-496B-96C0-D44F0DBD5F26}
AppName=MyPlayerGO
AppVersion={#AppVersion}
AppVerName=MyPlayerGO {#AppVersion}
AppPublisher=WhiteBr1ck
AppPublisherURL=https://github.com/WhiteBr1ck/MyPlayerGO
AppSupportURL=https://github.com/WhiteBr1ck/MyPlayerGO/issues
AppUpdatesURL=https://github.com/WhiteBr1ck/MyPlayerGO/releases
AppCopyright=Copyright (C) 2026 WhiteBr1ck
DefaultDirName={localappdata}\Programs\MyPlayerGO
DefaultGroupName=MyPlayerGO
DisableProgramGroupPage=yes
DisableWelcomePage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
UsePreviousAppDir=yes
UsePreviousTasks=yes
CloseApplications=yes
RestartApplications=no
ChangesAssociations=yes
LicenseFile=..\..\LICENSE
SetupIconFile=..\..\assets\brand\MyPlayerGO.ico
WizardSmallImageFile=..\..\assets\brand\icon\icon-64.png,..\..\assets\brand\icon\icon-96.png,..\..\assets\brand\icon\icon-128.png
UninstallDisplayIcon={app}\MyPlayerGO.exe
UninstallDisplayName=MyPlayerGO
OutputDir={#OutputDir}
OutputBaseFilename=MyPlayerGO-Setup-{#AppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ShowLanguageDialog=auto
VersionInfoVersion={#NumericVersion}
VersionInfoProductName=MyPlayerGO
VersionInfoProductVersion={#NumericVersion}
VersionInfoDescription=MyPlayerGO Setup

[Languages]
Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[CustomMessages]
chinesesimplified.AssocGroup=文件关联：
chinesesimplified.AssocVideo=用 MyPlayerGO 打开视频文件
chinesesimplified.AssocAudio=用 MyPlayerGO 打开音频文件
chinesesimplified.DeleteData=是否同时删除 MyPlayerGO 的用户数据？%n%n包括设置、播放记录、媒体服务器、刮削的资料和缓存。删除后无法恢复。
english.AssocGroup=File associations:
english.AssocVideo=Open video files with MyPlayerGO
english.AssocAudio=Open audio files with MyPlayerGO
english.DeleteData=Also delete your MyPlayerGO data?%n%nThis includes settings, history, media servers, scraped metadata and caches. It can't be undone.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "assocvideo"; Description: "{cm:AssocVideo}"; GroupDescription: "{cm:AssocGroup}"
Name: "assocaudio"; Description: "{cm:AssocAudio}"; GroupDescription: "{cm:AssocGroup}"

[Files]
Source: "{#PackageDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\MyPlayerGO"; Filename: "{app}\MyPlayerGO.exe"; WorkingDir: "{app}"
Name: "{autodesktop}\MyPlayerGO"; Filename: "{app}\MyPlayerGO.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
; Associations go through the app's own code (internal/winx/assoc_windows.go):
; the same keys the 文件关联 setting writes. An update keeps what the user
; set since, so it skips this; so does an install with both boxes cleared
; (another copy may own the associations).
Filename: "{app}\MyPlayerGO.exe"; Parameters: "--register-assoc={code:AssocKinds}"; Flags: runhidden waituntilterminated; Check: WantsAssoc
Filename: "{app}\MyPlayerGO.exe"; Description: "{cm:LaunchProgram,MyPlayerGO}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Close what runs from this folder (the app, its players, their mpv), then
; remove the associations.
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -NonInteractive -Command ""Get-Process MyPlayerGO,mpv -ErrorAction SilentlyContinue | Where-Object {{ $_.Path -like '{app}\*' } | Stop-Process -Force"""; Flags: runhidden waituntilterminated; RunOnceId: "CloseApp"
Filename: "{app}\MyPlayerGO.exe"; Parameters: "--unregister-assoc"; Flags: runhidden waituntilterminated; RunOnceId: "UnregisterAssoc"

[UninstallDelete]
; Files the app writes into its own folder (shaders, scripts) and the
; downloaded updates; user data is asked about below.
Type: filesandordirs; Name: "{app}\runtime"
Type: filesandordirs; Name: "{localappdata}\MyPlayerGO\updates"

[Code]
function IsUpdate: Boolean;
begin
  Result := Pos('/UPDATE', UpperCase(GetCmdTail)) > 0;
end;

function WantsAssoc: Boolean;
begin
  Result := (not IsUpdate) and (WizardIsTaskSelected('assocvideo') or WizardIsTaskSelected('assocaudio'));
end;

function AssocKinds(Param: String): String;
begin
  Result := '';
  if WizardIsTaskSelected('assocvideo') then
    Result := 'video';
  if WizardIsTaskSelected('assocaudio') then
  begin
    if Result <> '' then
      Result := Result + ',';
    Result := Result + 'audio';
  end;
end;

{ The data folder chosen in 关于 (datadir.txt, UTF-8, in %APPDATA%\MyPlayerGO). }
function ChosenDataDir(Home: String): String;
var
  Lines: TArrayOfString;
begin
  Result := '';
  if LoadStringsFromFile(AddBackslash(Home) + 'datadir.txt', Lines) and (GetArrayLength(Lines) > 0) then
    Result := Trim(Lines[0]);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Home, Chosen: String;
begin
  if (CurUninstallStep <> usPostUninstall) or UninstallSilent then
    exit;
  if MsgBox(CustomMessage('DeleteData'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) <> IDYES then
    exit;
  Home := ExpandConstant('{userappdata}\MyPlayerGO');
  Chosen := ChosenDataDir(Home);
  { Only a folder that really holds MyPlayerGO's data. }
  if (Chosen <> '') and DirExists(Chosen) and FileExists(AddBackslash(Chosen) + 'state.json') then
    DelTree(Chosen, True, True, True);
  DelTree(Home, True, True, True);
  DelTree(ExpandConstant('{localappdata}\MyPlayerGO'), True, True, True);
end;
