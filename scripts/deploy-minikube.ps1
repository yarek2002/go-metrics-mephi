$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
$profile = 'go-metrics-lab'
$namespace = 'go-metrics'

function Invoke-Checked {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Command failed (exit $LASTEXITCODE)." }
}

try {
    foreach ($command in 'docker','minikube','kubectl','helm') {
        if (!(Get-Command $command -ErrorAction SilentlyContinue)) {
            throw "$command is required. Install it and reopen PowerShell."
        }
    }

    $evidence = New-Item -ItemType Directory -Force -Path ('evidence/k8s-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
    Invoke-Checked minikube @('start','-p',$profile,'--driver=docker','--cpus=2','--memory=4096')
    Invoke-Checked minikube @('-p',$profile,'addons','enable','metrics-server')
    Invoke-Checked minikube @('-p',$profile,'addons','enable','ingress')
    Invoke-Checked minikube @('-p',$profile,'image','load','go-metrics:local','--overwrite=true')
    Invoke-Checked kubectl @('--context',$profile,'apply','-f','k8s/namespace.yaml')

    Invoke-Checked helm @('--kube-context',$profile,'upgrade','--install','redis','oci://registry-1.docker.io/bitnamicharts/redis','-n',$namespace,'-f','k8s/redis-values.yaml','--wait','--timeout','5m') |
        Tee-Object -FilePath (Join-Path $evidence.FullName 'redis-helm.txt')
    Invoke-Checked kubectl @('--context',$profile,'-n',$namespace,'apply','--dry-run=server','-f','k8s/app.yaml')
    Invoke-Checked kubectl @('--context',$profile,'-n',$namespace,'apply','-f','k8s/app.yaml')
    Invoke-Checked kubectl @('--context',$profile,'-n',$namespace,'rollout','status','deployment/go-metrics','--timeout=180s')
    Invoke-Checked kubectl @('--context',$profile,'-n',$namespace,'get','pods,svc,ingress,hpa','-o','wide') |
        Tee-Object -FilePath (Join-Path $evidence.FullName 'resources.txt')
    Write-Host "Evidence saved to $($evidence.FullName)"
} finally {
    Pop-Location
}
