package repository

import "github.com/supanadit/forge/domain"

// TranslateComponent converts a decoded ComponentDTO into a domain.Step.
func TranslateComponent(c ComponentDTO) domain.Step {
	return domain.Step{
		Name:      c.Name,
		DependsOn: c.Needs,
		Ops:       mapOperations(c.Ops),
	}
}

func mapOperations(dtos []OperationDTO) []domain.Operation {
	if len(dtos) == 0 {
		return nil
	}
	out := make([]domain.Operation, 0, len(dtos))
	for _, d := range dtos {
		op := domain.Operation{Raw: d.Raw, Touch: d.Touch, Remove: d.Remove}
		if d.User != nil {
			op.User = &domain.UserOp{Name: d.User.Name, CreateHome: d.User.CreateHome, System: d.User.System, Shell: d.User.Shell}
		}
		for _, m := range d.Mkdir {
			op.Mkdir = append(op.Mkdir, domain.MkdirOp{Path: m.Path, Mode: m.Mode, Owner: m.Owner})
		}
		for _, c := range d.Chown {
			op.Chown = append(op.Chown, domain.ChownOp{Path: c.Path, Owner: c.Owner, Group: c.Group, Recursive: c.Recursive})
		}
		for _, c := range d.Chmod {
			op.Chmod = append(op.Chmod, domain.ChmodOp{Path: c.Path, Mode: c.Mode})
		}
		for _, c := range d.Copy {
			op.Copy = append(op.Copy, domain.CopyOp{From: c.From, To: c.To, Mode: c.Mode, Recursive: c.Recursive, PreserveLinks: c.PreserveLinks})
		}
		for _, mv := range d.Move {
			op.Move = append(op.Move, domain.MoveOp{From: mv.From, To: mv.To})
		}
		for _, sl := range d.Symlink {
			op.Symlink = append(op.Symlink, domain.SymlinkOp{Target: sl.Target, Link: sl.Link, Force: sl.Force})
		}
		for _, w := range d.Write {
			op.Write = append(op.Write, domain.WriteOp{Path: w.Path, Content: w.Content, Mode: w.Mode, Owner: w.Owner, Append: w.Append})
		}
		if d.Prune != nil {
			op.Prune = &domain.PruneOp{Root: d.Prune.Root, Dirs: d.Prune.Dirs, Names: d.Prune.Names, Keep: d.Prune.Keep}
		}
		if d.Exec != nil {
			op.Exec = &domain.ExecOp{Cmd: d.Exec.Cmd, Args: d.Exec.Args, Dir: d.Exec.Dir, Env: d.Exec.Env}
		}
		if d.SeedPkg != nil {
			op.SeedPkg = &domain.SeedPkgOp{
				Dest: d.SeedPkg.Dest, ABI: d.SeedPkg.ABI, Origin: d.SeedPkg.Origin,
				Runtime: d.SeedPkg.Runtime, Receipts: d.SeedPkg.Receipts, KeepGconv: d.SeedPkg.KeepGconv,
			}
		}
		if d.Pkg != nil {
			op.Pkg = &domain.PkgOp{Build: d.Pkg.Build, Runtime: d.Pkg.Runtime, Remove: d.Pkg.Remove}
		}
		if d.Packages != nil {
			op.Packages = mapPackages(d.Packages)
		}
		if d.Source != nil {
			op.SourceInstall = mapSourceInstall(d.Source)
		}
		if d.Binary != nil {
			op.BinaryInstall = mapBinaryInstall(d.Binary)
		}
		if len(d.Verify) > 0 {
			op.Verify = mapVerify(d.Verify)
		}
		if d.Generate != nil {
			op.Generate = &domain.GenerateOp{Tool: d.Generate.Tool, Input: d.Generate.Input, Out: d.Generate.Out, Flags: d.Generate.Flags}
		}
		out = append(out, op)
	}
	return out
}

func mapPackages(d *PackagesOpDTO) *domain.PackagesOp {
	po := &domain.PackagesOp{Build: d.Build, Runtime: d.Runtime, Remove: d.Remove}
	for _, c := range d.Conditional {
		po.Conditional = append(po.Conditional, domain.ConditionalApt{
			Category: c.Category,
			When:     domain.VersionCondition{Var: c.When.Var, Gte: c.When.Gte, Lte: c.When.Lte, Gt: c.When.Gt, Lt: c.When.Lt, Eq: c.When.Eq},
			Packages: c.Packages,
		})
	}
	return po
}

func mapSourceInstall(d *SourceInstallDTO) *domain.SourceInstall {
	return &domain.SourceInstall{
		Type: d.Type, URL: d.URL, Ref: d.Ref, Strategy: d.Strategy,
		ConfigureScript: d.ConfigureScript, BuildTarget: d.BuildTarget,
		Flags: d.Flags, Prefix: d.Prefix, Jobs: d.Jobs, InstallTarget: d.InstallTarget,
		Version: d.Version, License: d.License,
		Checksum: d.Checksum, ChecksumType: d.ChecksumType,
		Env: d.Env, Verify: mapVerify(d.Verify),
		Before: mapOperations(d.Before),
		After:  mapOperations(d.After),
	}
}

func mapBinaryInstall(d *BinaryInstallDTO) *domain.BinaryInstall {
	bi := &domain.BinaryInstall{URL: d.URL, Version: d.Version, License: d.License}
	for _, c := range d.Copy {
		bi.Copy = append(bi.Copy, domain.CopySpec{From: c.From, To: c.To, Mode: c.Mode})
	}
	return bi
}

func mapVerify(d []VerifyCheckDTO) []domain.VerifyCheck {
	if len(d) == 0 {
		return nil
	}
	out := make([]domain.VerifyCheck, 0, len(d))
	for _, v := range d {
		out = append(out, domain.VerifyCheck{File: v.File})
	}
	return out
}
