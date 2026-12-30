# AWS demo

Run the fixture demo with a built binary:

```bash
TERRASPIN_BIN=/tmp/terraspin scripts/demo.sh
```

The following is the complete output captured from that command:

```text

=== sg_open_ssh_world ===

            .-.               CRITICAL  85/100   Fell over.
            |  '-._           █████████████████████████████████████░░░░░░░
      ______|      '-._
     |______|       _.-'      1 create
            |  _.-'           1 policy finding
  ----------'-'---------

  create   aws_security_group.open_ssh_world                       critical 85
           critical SSH is open to the internet.
                    fix: Restrict SSH access to trusted CIDR ranges.
                    AWS-SG-001

  next: fix the finding above and plan again

=== rds_insecure ===
                 //
       _        //            HIGH  60/100   Wobbling hard.
      / ''--.._//             ██████████████████████████░░░░░░░░░░░░░░░░░░
     /         ''--._
     '-._        _.-'         1 create
  ( (    \  _.-'   ) )        3 policy findings
  --------\/----------

  create   aws_db_instance.insecure                                    high 60
           high     An RDS instance is publicly accessible.
                    fix: Set publicly_accessible to false unless public
                         database access is required.
                    AWS-RDS-001
           high     An RDS instance does not enable storage encryption.
                    fix: Set storage_encrypted to true for the RDS instance.
                    AWS-RDS-002
           medium   An RDS instance does not enable deletion protection.
                    fix: Set deletion_protection to true for the RDS instance.
                    AWS-RDS-003

  next: fix the 3 findings above and plan again

=== eks_public_endpoint ===
                 //
       _        //            HIGH  60/100   Wobbling hard.
      / ''--.._//             ██████████████████████████░░░░░░░░░░░░░░░░░░
     /         ''--._
     '-._        _.-'         1 create
  ( (    \  _.-'   ) )        1 policy finding
  --------\/----------

  create   aws_eks_cluster.public_endpoint                             high 60
           high     An EKS public endpoint allows internet access.
                    fix: Restrict public_access_cidrs or disable
                         endpoint_public_access.
                    AWS-EKS-001

  next: fix the finding above and plan again

=== sg_clean ===
           ||
           ||                 LOW  25/100   Spinning steady.
    .------''------.          ███████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░
    '-._        _.-'
        '-.  .-'              1 create
           \/                 No dependents, no findings.
  ------------------

  1 low-risk change hidden, use -v to show

  next: no rule matched, review the diff as usual
```

## Optional recording

If the repository owner already has asciinema, record the script with:

```bash
TERRASPIN_BIN=/path/to/terraspin asciinema rec --command ./scripts/demo.sh docs/demo.cast
```

If the owner already has VHS, create a local tape that runs `TERRASPIN_BIN=/path/to/terraspin ./scripts/demo.sh`, then run `vhs demo.tape`. Neither recorder is required for the demo.
