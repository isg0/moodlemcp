# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# PSScriptAnalyzer settings for scripts/launch.ps1 and this file
# (scripts/check.sh scripts); both are UTF-8 with a BOM. Warnings and
# errors fail the step. The syntax must work in Windows PowerShell 5.1 and
# in PowerShell 7. The command and type compatibility rules stay off:
# their profiles flag members that the .NET of a current Windows has
# (RuntimeInformation.OSArchitecture).
@{
	Severity            = @('Error', 'Warning')
	IncludeDefaultRules = $true
	Rules               = @{
		PSUseCompatibleSyntax = @{
			Enable         = $true
			TargetVersions = @('5.1', '7.0')
		}
	}
}
