#Requires -RunAsAdministrator
$ErrorActionPreference = 'Stop'

if ($Dns1) {
    # 다시 실행해도 규칙이 중복되지 않게 기존 규칙을 지운다.
    Get-DnsClientNrptRule | Where-Object { $_.Namespace -contains ".$Domain" } | Remove-DnsClientNrptRule -Force
    Add-DnsClientNrptRule -Namespace ".$Domain" -NameServers $Dns1, $Dns2
    Clear-DnsClientCache
}

if ($RootCa.Trim()) {
    $crt = Join-Path $env:TEMP 'private-apps-root.crt'
    Set-Content -Path $crt -Value $RootCa -Encoding ascii
    Import-Certificate -FilePath $crt -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
    Remove-Item $crt
    # Firefox는 자체 저장소를 쓰므로 OS 신뢰 저장소를 따르게 한다.
    $ff = 'HKLM:\SOFTWARE\Policies\Mozilla\Firefox\Certificates'
    New-Item -Path $ff -Force | Out-Null
    Set-ItemProperty -Path $ff -Name ImportEnterpriseRoots -Value 1 -Type DWord
}

try {
    Invoke-WebRequest "https://whoami.$Domain" -UseBasicParsing -TimeoutSec 10 | Out-Null
    "완료: https://whoami.$Domain 접속 확인"
} catch {
    Write-Error "설정은 끝났지만 접속 확인에 실패했습니다. VPN 연결과 브라우저의 보안 DNS(DoH) 설정을 확인하세요."
}
