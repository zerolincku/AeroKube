package model

// RemoteFileEntry 描述节点或 Pod 容器目录中的单个文件/目录条目。
type RemoteFileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	Size      int64  `json:"size"`
	ModTime   string `json:"mod_time"`
	IsDir     bool   `json:"is_dir"`
	IsSymlink bool   `json:"is_symlink"`
}

// RemoteFileListResult 返回远程目录路径及条目列表。
type RemoteFileListResult struct {
	Path  string            `json:"path"`
	Items []RemoteFileEntry `json:"items"`
}

// RemoteFileUploadResult 返回文件上传成功后的远程路径与字节大小。
type RemoteFileUploadResult struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// RemoteCommandResult 表示在节点宿主机或 Pod 容器中执行非交互式命令的结果。
type RemoteCommandResult struct {
	Target    string `json:"target"`
	Container string `json:"container,omitempty"`
	Command   string `json:"command"`
	ExitCode  int    `json:"exit_code"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated,omitempty"`
}
