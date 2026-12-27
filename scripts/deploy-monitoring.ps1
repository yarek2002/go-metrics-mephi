$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
function Invoke-Checked {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Command failed (exit $LASTEXITCODE)." }
}
try {
    $profile = 'go-metrics-lab'
    $image = 'go-metrics:monitoring'
    Invoke-Checked docker @('build','-t',$image,'.')
    Invoke-Checked minikube @('-p',$profile,'image','load',$image,'--overwrite=true')
    $kubectl = @('-p',$profile,'kubectl','--','-n','go-metrics')
    Invoke-Checked minikube ($kubectl + @('set','image','deployment/go-metrics',"go-metrics=$image"))
    Invoke-Checked minikube ($kubectl + @('rollout','restart','deployment/go-metrics'))
    Invoke-Checked minikube ($kubectl + @('rollout','status','deployment/go-metrics','--timeout=180s'))
    Invoke-Checked helm @('repo','add','prometheus-community','https://prometheus-community.github.io/helm-charts','--force-update')
    Invoke-Checked helm @('--kube-context',$profile,'upgrade','--install','prometheus','prometheus-community/prometheus','-n','monitoring','--create-namespace','-f','k8s/prometheus-values.yaml','--wait','--timeout','5m')
    Invoke-Checked minikube @('-p',$profile,'kubectl','--','-n','monitoring','get','pods,svc')
} finally {
    Pop-Location
}
